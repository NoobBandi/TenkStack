package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/NoobBandi/TenkStack/internal/images"
	"github.com/NoobBandi/TenkStack/internal/providers"
	"github.com/NoobBandi/TenkStack/internal/webtools"
)

// logRequestShape reports the shape of a completion request, never the
// prompt text: third-party agents are opaque about which knobs they send,
// and this proxy is the one place that sees the bytes.
func logRequestShape(path string, body []byte, r *http.Request) {
	if len(body) == 0 {
		return
	}
	shape := ""
	switch {
	case strings.HasPrefix(path, "chat/completions"):
		shape = "openai"
	case strings.HasPrefix(path, "messages") && !strings.HasPrefix(path, "messages/count"):
		shape = "anthropic"
	case strings.HasPrefix(path, "responses"):
		shape = "responses"
	default:
		return
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return
	}
	agent := r.Header.Get("User-Agent")
	if len(agent) > 40 {
		agent = agent[:40]
	}
	if agent == "" {
		agent = "?"
	}
	tools, _ := payload["tools"].([]any)
	if shape == "responses" {
		items, _ := payload["input"].([]any)
		var kinds []string
		for _, item := range items {
			m, _ := item.(map[string]any)
			if m == nil || m["type"] != "function_call_output" {
				continue
			}
			switch out := m["output"].(type) {
			case string:
				kinds = append(kinds, "<string>")
			case []any:
				for _, part := range out {
					if p, ok := part.(map[string]any); ok {
						if t, ok := p["type"].(string); ok {
							kinds = append(kinds, t)
						} else {
							kinds = append(kinds, "<no type>")
						}
					} else {
						kinds = append(kinds, "<other>")
					}
				}
			}
		}
		log.Printf("/v1 responses from %s: model=%v input=%d tools=%d tool_output_types=%v", agent, payload["model"], len(items), len(tools), kinds)
		return
	}
	messages, _ := payload["messages"].([]any)
	turns := len(messages)
	if shape == "anthropic" && payload["system"] != nil {
		turns++
	}
	multimodal := false
	for _, m := range messages {
		if mm, ok := m.(map[string]any); ok {
			if _, isList := mm["content"].([]any); isList {
				multimodal = true
			}
		}
	}
	reasoning := map[string]any{}
	for _, key := range []string{"chat_template_kwargs", "reasoning_budget_tokens", "thinking", "reasoning", "reasoning_effort", "enable_thinking"} {
		if v, ok := payload[key]; ok {
			reasoning[key] = v
		}
	}
	maxTokens := payload["max_tokens"]
	if maxTokens == nil {
		maxTokens = payload["max_completion_tokens"]
	}
	log.Printf("/v1 %s request from %s: model=%v messages=%d tools=%d stream=%v max_tokens=%v temperature=%v multimodal=%v reasoning_fields=%v",
		shape, agent, payload["model"], turns, len(tools), payload["stream"], maxTokens, payload["temperature"], multimodal, reasoning)
}

var droppedHeaders = map[string]bool{"host": true, "authorization": true, "x-api-key": true, "cookie": true, "content-length": true, "connection": true}

// maxV1Body bounds one request to the model API. Images arrive inline as
// base64, so it is generous; it exists so one request cannot exhaust memory.
const maxV1Body = 256 << 20

// upstreamClient does not follow redirects: a redirect from llama-swap
// would lead outside /v1, which is all a key or a member may reach.
var upstreamClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// upstreamPath is whether the decoded path after /v1/ stays under /v1/
// once llama-swap reads it. The mux has already decoded %2F, so
// "..%2Flogs" arrives here as "../logs" and would reach the rest of
// llama-swap's API.
func upstreamPath(path string) bool {
	if strings.ContainsAny(path, "\\?#%") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// proxyV1 forwards /v1/* to llama-swap behind the console's authentication,
// streaming the response so a completion arrives token by token.
func (s *Server) proxyV1(w http.ResponseWriter, r *http.Request) {
	// While a benchmark runs, outside requests wait; those let in
	// are counted until their response has streamed, which is what a run
	// drains before it starts.
	leave, resumeAt, admitted := s.benchGate().Enter()
	if !admitted {
		pausedV1(w, resumeAt)
		return
	}
	defer leave()
	path := r.PathValue("path")
	if !upstreamPath(path) {
		fail(w, http.StatusNotFound, "not a model API path")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxV1Body))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	logRequestShape(path, body, r)
	// A format llama.cpp's decoder cannot read is re-encoded here rather
	// than rejected upstream.
	body = images.Transcode(body)

	if r.Method == http.MethodPost && strings.HasSuffix(path, "chat/completions") && len(body) > 0 && s.Settings.Get("vision_cache") != 0 {
		var payload map[string]any
		if json.Unmarshal(body, &payload) == nil && payload != nil {
			if rewritten, replaced := s.Vision.Rewrite(payload); replaced > 0 {
				if b, err := json.Marshal(rewritten); err == nil {
					body = b
					log.Printf("vision cache: %d image(s) served as description", replaced)
				}
			}
		}
	}
	// Only requests that name a model can cause one to be loaded; reads must
	// not stall behind an eviction.
	model := ""
	if r.Method == http.MethodPost && len(body) > 0 {
		var probe struct {
			Model any `json:"model"`
		}
		if json.Unmarshal(body, &probe) == nil {
			if wanted, ok := probe.Model.(string); ok {
				model = wanted
				if status, detail := s.makeRoom(r.Context(), wanted); status != 0 {
					fail(w, status, detail)
					return
				}
			}
		}
	}

	body = s.fitForProvider(path, body)
	if r.Method == http.MethodPost {
		plan, err := webtools.Prepare(path, body, s.webGrant(r))
		if refusal, ok := err.(*webtools.Refusal); ok {
			refusal.Write(w)
			return
		}
		if plan != nil {
			s.runWebTools(w, r, path, plan)
			return
		}
	}
	body, asked := s.askUsagePerChunk(path, body)

	target := s.LlamaSwap.Base + "/v1/" + path
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	upstream, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	for key, values := range r.Header {
		if droppedHeaders[strings.ToLower(key)] {
			continue
		}
		for _, v := range values {
			upstream.Header.Add(key, v)
		}
	}
	resp, err := upstreamClient.Do(upstream)
	if err != nil {
		fail(w, http.StatusBadGateway, "llama-swap unreachable: "+err.Error())
		return
	}
	defer resp.Body.Close()
	contentType := resp.Header.Get("Content-Type")
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if strings.Contains(contentType, "event-stream") {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Method == http.MethodGet && resp.StatusCode == http.StatusOK && (path == "models" || strings.HasPrefix(path, "models/")) {
		raw, err := io.ReadAll(resp.Body)
		if err == nil {
			raw = s.describeModels(raw)
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(raw)
		return
	}
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	// A streamed reply from an engine that logs nothing per request is
	// measured on its way through; llama.cpp reports its own.
	var m *meter
	if resp.StatusCode == http.StatusOK && strings.Contains(contentType, "event-stream") && model != "" &&
		strings.HasSuffix(path, "completions") {
		if key := s.Models.ProviderKeys()[s.Config.CanonicalModel(model)]; key != "" && formOf(key) != providers.FormLlama {
			name := key
			if p := providers.Get(key); p != nil {
				name = p.Name
			}
			m = newMeter(&s.meters, s.measured(), s.Config.CanonicalModel(model), name)
			defer m.finish()
		}
	}
	// The usage the proxy asked for is read here and taken out again before
	// the client sees the stream.
	var filter *usageFilter
	if asked != nil && strings.Contains(contentType, "event-stream") {
		filter = &usageFilter{asked: *asked}
	}
	buf := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if m != nil {
				m.feedBytes(buf[:n])
			}
			out := buf[:n]
			if filter != nil {
				out = filter.feed(out)
			}
			if _, werr := w.Write(out); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			if filter != nil {
				w.Write(filter.flush())
			}
			return
		}
	}
}

// measured is the book of what the proxy measured, kept where the server
// was told to keep it.
func (s *Server) measured() *meterBook {
	s.bookOnce.Do(func() { s.book.Path = s.MeterHistory })
	return &s.book
}

// fitForProvider bends a request to what the model's runtime accepts.
// llama-server treats max_tokens as a ceiling and stops at the context;
// vLLM refuses the request outright when it exceeds the context, and the
// console's chat -- and any client that says "as much as you can" the
// llama-server way -- sends numbers far above it. For such an engine the
// field goes when it is over the context, and the engine then uses what is
// left. Fields the entry would refuse as it is started -- vLLM's min_p
// while it speculates -- go too, since a refusal arrives as an error inside
// a 200 stream that most clients show as nothing at all.
func (s *Server) fitForProvider(path string, body []byte) []byte {
	if !strings.HasSuffix(path, "completions") || len(body) == 0 {
		return body
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil || payload == nil {
		return body
	}
	model, _ := payload["model"].(string)
	if model == "" {
		return body
	}
	id := s.Config.CanonicalModel(model)
	changed := false
	for _, key := range s.Models.Refused()[id] {
		if _, ok := payload[key]; ok {
			delete(payload, key)
			changed = true
		}
	}
	if p := providers.Get(s.Models.ProviderKeys()[id]); p != nil && p.DropMaxTokens {
		ctx := s.Models.ContextSizes()[id]
		for _, key := range []string{"max_tokens", "max_completion_tokens"} {
			if n, ok := payload[key].(float64); ok && ctx > 0 && int(n) >= ctx {
				delete(payload, key)
				changed = true
			}
		}
	}
	if !changed {
		return body
	}
	if b, err := json.Marshal(payload); err == nil {
		return b
	}
	return body
}

// describeModels adds to a /v1/models reply what each model takes, in the
// fields OpenRouter's model list uses, which clients read to size their
// window and to offer images, tools and a thinking level: context_length,
// architecture (input and output modalities), supported_parameters and
// reasoning. llama-swap lists names only. Only what the config says is
// added: a window it does not state is left out rather than guessed.
func (s *Server) describeModels(raw []byte) []byte {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		return raw
	}
	contexts := s.Models.ContextSizes()
	caps := s.configCapabilities()
	add := func(m map[string]any) bool {
		id, _ := m["id"].(string)
		id = s.Config.CanonicalModel(id)
		c, known := caps[id]
		if !known {
			return false
		}
		if n := contexts[id]; n > 0 {
			m["context_length"] = n
		}
		in := []string{"text"}
		if c.Vision {
			in = append(in, "image")
		}
		if c.Audio {
			in = append(in, "audio")
		}
		m["architecture"] = map[string]any{
			"modality":          strings.Join(in, "+") + "->text",
			"input_modalities":  in,
			"output_modalities": []string{"text"},
		}
		params := []string{"max_tokens", "stop", "stream"}
		if c.Tools {
			params = append(params, "tools", "tool_choice")
		}
		if c.ReasoningEffort != nil {
			params = append(params, "reasoning_effort")
		}
		for _, name := range c.Params {
			if !slices.Contains(params, name) {
				params = append(params, name)
			}
		}
		sort.Strings(params[3:])
		m["supported_parameters"] = params
		if e := c.ReasoningEffort; e != nil {
			r := map[string]any{"supported_efforts": e.Levels, "mandatory": c.NoChatTemplate}
			if e.Default != "" {
				r["default_effort"] = e.Default
			}
			m["reasoning"] = r
		}
		return true
	}
	changed := false
	if list, ok := payload["data"].([]any); ok {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok && add(m) {
				changed = true
			}
		}
	} else if _, ok := payload["id"]; ok {
		changed = add(payload)
	}
	if !changed {
		return raw
	}
	// Unescaped, so the modality reads text+image->text rather than with
	// its arrow as \u003e.
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if enc.Encode(payload) == nil {
		return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
	}
	return raw
}
