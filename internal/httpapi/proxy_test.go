package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NoobBandi/TenkStack/internal/llamaswap"
)

// A vLLM entry that speculates refuses min_p outright, inside a 200 stream
// the chat showed as nothing; the proxy leaves it out, and only there.
func TestFitForProviderDropsRefusedFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`macros:
  vllm-intel: /x/vllm-intel.sh
  llama-intel: /x/llama-server-intel.sh
models:
  spec:
    cmd: |
      ${vllm-intel}
      --model /m
      --max-model-len 65536
      --speculative-config '{"method":"qwen3_5_mtp","num_speculative_tokens":3}'
  plain:
    cmd: |
      ${vllm-intel}
      --model /m
      --max-model-len 65536
  gguf:
    cmd: |
      ${llama-intel}
      --model /m.gguf
      --ctx-size 65536
`), 0o644)
	store := llamaswap.NewStore(path)
	store.SkipVerdict = true
	s := &Server{Config: store, Models: &llamaswap.Models{Store: store, Dir: dir}}

	fit := func(model string) map[string]any {
		body, _ := json.Marshal(map[string]any{"model": model, "min_p": 0.05, "logit_bias": map[string]int{"1": 2},
			"top_k": 20, "max_tokens": 131072})
		var out map[string]any
		json.Unmarshal(s.fitForProvider("chat/completions", body), &out)
		return out
	}
	if got := fit("spec"); got["min_p"] != nil || got["logit_bias"] != nil || got["top_k"] == nil || got["max_tokens"] != nil {
		t.Errorf("speculating vLLM entry: %v", got)
	}
	if got := fit("plain"); got["min_p"] == nil || got["max_tokens"] != nil {
		t.Errorf("plain vLLM entry keeps min_p and loses the oversized max_tokens: %v", got)
	}
	if got := fit("gguf"); got["min_p"] == nil || got["max_tokens"] == nil {
		t.Errorf("llama.cpp entry is left alone: %v", got)
	}
}

// /v1/models describes each model the way OpenRouter's list does, from
// what the config says: the window from --ctx-size or stated, modalities,
// the request fields it takes, and its thinking levels.
func TestModelsListDescribesModels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`models:
  gguf:
    cmd: llama-server --model /m.gguf --ctx-size 65536
  scripted:
    cmd: /opt/engine/serve.sh ${PORT}
    metadata:
      capabilities:
        vision: true
        tools: true
        reasoning_effort: {levels: [low, high, max], default: high}
        params: [temperature, top_p, seed]
        chat_template: false
        context: 513024
  unsaid:
    cmd: /opt/engine/serve.sh ${PORT}
`), 0o644)
	store := llamaswap.NewStore(path)
	store.SkipVerdict = true
	s := &Server{Config: store, Models: &llamaswap.Models{Store: store, Dir: dir}}

	var list struct {
		Data []map[string]any `json:"data"`
	}
	raw := []byte(`{"object":"list","data":[{"id":"gguf"},{"id":"scripted"},{"id":"unsaid"},{"id":"elsewhere"}]}`)
	if err := json.Unmarshal(s.describeModels(raw), &list); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, m := range list.Data {
		got[m["id"].(string)] = m
	}
	enc := func(v any) string {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(v)
		return strings.TrimSpace(b.String())
	}

	if got["gguf"]["context_length"] != float64(65536) {
		t.Errorf("gguf context_length = %v", got["gguf"]["context_length"])
	}
	if a := enc(got["gguf"]["architecture"]); a != `{"input_modalities":["text"],"modality":"text->text","output_modalities":["text"]}` {
		t.Errorf("gguf architecture = %s", a)
	}
	if got["gguf"]["reasoning"] != nil {
		t.Errorf("gguf states no thinking levels: %v", got["gguf"]["reasoning"])
	}

	sc := got["scripted"]
	if sc["context_length"] != float64(513024) {
		t.Errorf("scripted context_length = %v", sc["context_length"])
	}
	if a := enc(sc["architecture"]); a != `{"input_modalities":["text","image"],"modality":"text+image->text","output_modalities":["text"]}` {
		t.Errorf("scripted architecture = %s", a)
	}
	if p := enc(sc["supported_parameters"]); p != `["max_tokens","stop","stream","reasoning_effort","seed","temperature","tool_choice","tools","top_p"]` {
		t.Errorf("scripted supported_parameters = %s", p)
	}
	if r := enc(sc["reasoning"]); r != `{"default_effort":"high","mandatory":true,"supported_efforts":["low","high","max"]}` {
		t.Errorf("scripted reasoning = %s", r)
	}

	if _, ok := got["unsaid"]["context_length"]; ok {
		t.Errorf("a window nobody states was guessed: %v", got["unsaid"]["context_length"])
	}
	if got["elsewhere"]["architecture"] != nil {
		t.Errorf("a model the config does not hold was described: %v", got["elsewhere"])
	}

	var one map[string]any
	json.Unmarshal(s.describeModels([]byte(`{"id":"scripted","object":"model"}`)), &one)
	if one["context_length"] != float64(513024) {
		t.Errorf("one model: %v", one)
	}
	if out := s.describeModels([]byte("not json")); string(out) != "not json" {
		t.Errorf("a body that is not JSON changed: %q", out)
	}
}

// The mux decodes %2F before the handler sees the path, so these are what
// /v1/..%2Flogs and its relatives arrive as.
func TestUpstreamPathStaysUnderV1(t *testing.T) {
	for _, p := range []string{"chat/completions", "models", "audio/transcriptions", "models/qwen3.6-27b"} {
		if !upstreamPath(p) {
			t.Errorf("%q should pass", p)
		}
	}
	for _, p := range []string{"../logs", "..", "a/../../api/captures/7", "./x", `..\logs`, "a?b", "a#b", "a%2e%2e"} {
		if upstreamPath(p) {
			t.Errorf("%q should be refused", p)
		}
	}
}
