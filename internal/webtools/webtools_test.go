package webtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NoobBandi/TenkStack/internal/api"
)

type fakeBackend struct {
	queries []string
	reads   []string
	fail    bool
}

func (f *fakeBackend) Search(_ context.Context, q string, limit int) (api.SearchResponse, error) {
	f.queries = append(f.queries, q)
	if f.fail {
		return api.SearchResponse{}, errors.New("searxng is down")
	}
	return api.SearchResponse{Query: q, Answers: []any{}, Results: []api.SearchHit{
		{Title: "Taipei - Wikipedia", URL: "https://en.wikipedia.org/wiki/Taipei", Snippet: "Taipei is the capital of Taiwan.", Published: "2026-01-02T00:00:00"},
		{Title: "Spam", URL: "https://spam.example.com/x", Snippet: "buy now"},
	}}, nil
}

func (f *fakeBackend) Read(_ context.Context, u, q string) (map[string]any, error) {
	f.reads = append(f.reads, u)
	return map[string]any{"url": u, "title": "A page", "text": "The page text.", "truncated": false}, nil
}

// engine answers each request with the next scripted reply, and keeps the
// bodies it was sent.
type engine struct {
	replies []func() *http.Response
	bodies  []map[string]any
}

func (e *engine) send(_ context.Context, body []byte) (*http.Response, error) {
	var m map[string]any
	json.Unmarshal(body, &m)
	e.bodies = append(e.bodies, m)
	if len(e.bodies) > len(e.replies) {
		return nil, errors.New("no more replies scripted")
	}
	return e.replies[len(e.bodies)-1](), nil
}

func sse(lines ...string) func() *http.Response {
	return func() *http.Response {
		return &http.Response{StatusCode: 200, Status: "200 OK",
			Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body:   io.NopCloser(strings.NewReader(strings.Join(lines, "\n\n") + "\n\n"))}
	}
}

func jsonReply(v string) func() *http.Response {
	return func() *http.Response {
		return &http.Response{StatusCode: 200, Status: "200 OK",
			Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(v))}
	}
}

func run(t *testing.T, path, body string, grant Grant, e *engine, b *fakeBackend) *httptest.ResponseRecorder {
	t.Helper()
	p, err := Prepare(path, []byte(body), grant)
	if err != nil || p == nil {
		t.Fatalf("Prepare: %v %v", p, err)
	}
	w := httptest.NewRecorder()
	p.Run(context.Background(), w, b, e.send)
	return w
}

type sent struct {
	name string
	data map[string]any
}

func events(t *testing.T, body string) []sent {
	t.Helper()
	var out []sent
	readEvents(strings.NewReader(body), func(ev event) (bool, error) {
		var m map[string]any
		if string(ev.data) != "[DONE]" {
			if err := json.Unmarshal(ev.data, &m); err != nil {
				t.Fatalf("bad event data %q", ev.data)
			}
		}
		out = append(out, sent{ev.name, m})
		return false, nil
	})
	return out
}

func TestPrepareLeavesOtherRequestsAlone(t *testing.T) {
	for path, body := range map[string]string{
		"chat/completions": `{"model":"m","messages":[],"tools":[{"type":"function","function":{"name":"f"}}]}`,
		"messages":         `{"model":"m","messages":[],"tools":[{"name":"f","input_schema":{}}]}`,
		"responses":        `{"model":"m","input":"hi","tools":[{"type":"function","name":"f"}]}`,
		"embeddings":       `{"model":"m","web_search_options":{}}`,
	} {
		if p, err := Prepare(path, []byte(body), Grant{true, true}); p != nil || err != nil {
			t.Errorf("%s: %v %v", path, p, err)
		}
	}
}

func TestFetchIsForAdministrators(t *testing.T) {
	body := `{"model":"m","messages":[],"tools":[{"type":"web_fetch_20250910","name":"web_fetch"}]}`
	_, err := Prepare("messages", []byte(body), Grant{Search: true})
	r, ok := err.(*Refusal)
	if !ok || r.Status != http.StatusForbidden {
		t.Fatalf("a member's key is refused web_fetch: %v", err)
	}
	w := httptest.NewRecorder()
	r.Write(w)
	if !strings.Contains(w.Body.String(), `"permission_error"`) {
		t.Errorf("refused in Anthropic's shape: %s", w.Body)
	}
	if p, err := Prepare("messages", []byte(body), Grant{true, true}); p == nil || err != nil {
		t.Errorf("an administrator's key gets it: %v", err)
	}
	// OpenAI's search opens pages only for administrators, and is not
	// refused for anyone else.
	p, _ := Prepare("responses", []byte(`{"model":"m","input":"q","tools":[{"type":"web_search"}]}`), Grant{Search: true})
	if p == nil || p.read || !p.search {
		t.Errorf("responses for a member: %+v", p)
	}
}

const anthropicFirst = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"usage":{"input_tokens":100,"output_tokens":0}}}`

func TestMessagesStream(t *testing.T) {
	e := &engine{replies: []func() *http.Response{
		sse(anthropicFirst,
			`event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me look."}}`,
			`event: content_block_stop
data: {"type":"content_block_stop","index":0}`,
			`event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_9","name":"web_search","input":{}}}`,
			`event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"taipei\"}"}}`,
			`event: content_block_stop
data: {"type":"content_block_stop","index":1}`,
			`event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
			`event: message_stop
data: {"type":"message_stop"}`),
		sse(strings.Replace(anthropicFirst, `"msg_1"`, `"msg_2"`, 1),
			`event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Taipei is the capital."}}`,
			`event: content_block_stop
data: {"type":"content_block_stop","index":0}`,
			`event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			`event: message_stop
data: {"type":"message_stop"}`),
	}}
	b := &fakeBackend{}
	w := run(t, "messages", `{"model":"m","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"capital of taiwan?"}],
		"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":3}]}`, Grant{Search: true}, e, b)
	evs := events(t, w.Body.String())
	var names []string
	for _, ev := range evs {
		names = append(names, ev.name)
	}
	want := "message_start content_block_start content_block_delta content_block_stop content_block_start content_block_delta content_block_stop " +
		"content_block_start content_block_stop content_block_start content_block_delta content_block_stop message_delta message_stop"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("events:\n got %s\nwant %s", got, want)
	}
	if id := evs[0].data["message"].(map[string]any)["id"]; id != "msg_1" {
		t.Errorf("one message, the first reply's: %v", id)
	}
	use := evs[4].data["content_block"].(map[string]any)
	if use["type"] != "server_tool_use" || use["id"] != "srvtoolu_9" || evs[4].data["index"] != 1.0 {
		t.Errorf("the call is shown as a server tool call: %v", evs[4].data)
	}
	result := evs[7].data["content_block"].(map[string]any)
	if result["type"] != "web_search_tool_result" || result["tool_use_id"] != "srvtoolu_9" || evs[7].data["index"] != 2.0 {
		t.Errorf("result block: %v", evs[7].data)
	}
	hits := result["content"].([]any)
	if len(hits) != 2 || hits[0].(map[string]any)["url"] != "https://en.wikipedia.org/wiki/Taipei" {
		t.Errorf("hits: %v", hits)
	}
	if evs[9].data["index"] != 3.0 {
		t.Errorf("the second reply's text follows the result: %v", evs[9].data)
	}
	delta := evs[12].data
	if delta["delta"].(map[string]any)["stop_reason"] != "end_turn" {
		t.Errorf("stop: %v", delta)
	}
	u := delta["usage"].(map[string]any)
	if u["input_tokens"] != 200.0 || u["output_tokens"] != 27.0 || u["server_tool_use"].(map[string]any)["web_search_requests"] != 1.0 {
		t.Errorf("usage adds up both replies: %v", u)
	}
	if len(b.queries) != 1 || b.queries[0] != "taipei" {
		t.Errorf("searched: %v", b.queries)
	}
	// What the engine was sent: a function tool, and then the call and its
	// result as a tool_use / tool_result pair.
	tools := e.bodies[0]["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "web_search" || tools[0].(map[string]any)["input_schema"] == nil {
		t.Errorf("tools for the engine: %v", tools)
	}
	msgs := e.bodies[1]["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("second request: %v", msgs)
	}
	asst := msgs[1].(map[string]any)["content"].([]any)
	if asst[1].(map[string]any)["type"] != "tool_use" || asst[1].(map[string]any)["input"].(map[string]any)["query"] != "taipei" {
		t.Errorf("assistant turn: %v", asst)
	}
	res := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if res["tool_use_id"] != "toolu_9" || !strings.Contains(res["content"].(string), "capital of Taiwan") {
		t.Errorf("tool result: %v", res)
	}
}

func TestMessagesJSONAndMaxUses(t *testing.T) {
	call := func(id string) func() *http.Response {
		return jsonReply(`{"id":"msg","type":"message","role":"assistant","model":"m","content":[{"type":"tool_use","id":"` + id +
			`","name":"web_search","input":{"query":"q"}}],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":5}}`)
	}
	e := &engine{replies: []func() *http.Response{call("toolu_a"), call("toolu_b"),
		jsonReply(`{"id":"msg","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":1}}`)}}
	b := &fakeBackend{}
	w := run(t, "messages", `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"x"}],
		"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":1,"blocked_domains":["example.com"]}]}`, Grant{Search: true}, e, b)
	var msg map[string]any
	json.Unmarshal(w.Body.Bytes(), &msg)
	content := msg["content"].([]any)
	kinds := []string{}
	for _, c := range content {
		kinds = append(kinds, c.(map[string]any)["type"].(string))
	}
	if strings.Join(kinds, ",") != "server_tool_use,web_search_tool_result,server_tool_use,web_search_tool_result,text" {
		t.Fatalf("content: %v", kinds)
	}
	if hits := content[1].(map[string]any)["content"].([]any); len(hits) != 1 {
		t.Errorf("the blocked domain is filtered out: %v", hits)
	}
	second := content[3].(map[string]any)["content"].(map[string]any)
	if second["error_code"] != "max_uses_exceeded" {
		t.Errorf("a search past max_uses: %v", second)
	}
	if len(b.queries) != 1 {
		t.Errorf("only one search ran: %v", b.queries)
	}
	if msg["stop_reason"] != "end_turn" || msg["usage"].(map[string]any)["output_tokens"] != 11.0 {
		t.Errorf("message: %v", msg)
	}
}

// A conversation sent back with Claude's server-tool blocks in it reaches
// the engine as tool_use and tool_result pairs, the result cut out of the
// assistant's turn into a user turn of its own.
func TestMessagesHistoryForEngine(t *testing.T) {
	snippet := encodeSnippet("the snippet")
	msgs := []any{
		map[string]any{"role": "user", "content": "q"},
		map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "looking"},
			map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": map[string]any{"query": "q"}},
			map[string]any{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": []any{
				map[string]any{"type": "web_search_result", "url": "https://a.org", "title": "A", "encrypted_content": snippet}}},
			map[string]any{"type": "text", "text": "answer"},
			map[string]any{"type": "tool_use", "id": "toolu_2", "name": "calc", "input": map[string]any{}},
		}},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_2", "content": "4"}}},
	}
	out := messagesForEngine(msgs)
	var roles []string
	for _, m := range out {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if strings.Join(roles, ",") != "user,assistant,user,assistant,user" {
		t.Fatalf("roles: %v", roles)
	}
	first := out[1].(map[string]any)["content"].([]any)
	if first[1].(map[string]any)["type"] != "tool_use" || first[1].(map[string]any)["id"] != "srvtoolu_1" {
		t.Errorf("the server call becomes a tool_use: %v", first)
	}
	result := out[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["tool_use_id"] != "srvtoolu_1" || !strings.Contains(result["content"].(string), "the snippet") {
		t.Errorf("result with its snippet: %v", result)
	}
	if n := len(out[3].(map[string]any)["content"].([]any)); n != 2 {
		t.Errorf("the rest of the turn: %v", out[3])
	}
	if out[4].(map[string]any)["content"].([]any)[0].(map[string]any)["tool_use_id"] != "toolu_2" {
		t.Errorf("the client's result stays: %v", out[4])
	}
}

func TestResponsesStream(t *testing.T) {
	e := &engine{replies: []func() *http.Response{
		sse(`event: response.created
data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","status":"in_progress","output":[]}}`,
			`event: response.output_item.added
data: {"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"web_search","arguments":""}}`,
			`event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","sequence_number":2,"output_index":0,"item_id":"fc_1","delta":"{\"query\":\"taipei\"}"}`,
			`event: response.output_item.done
data: {"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"web_search","arguments":"{\"query\":\"taipei\"}","status":"completed"}}`,
			`event: response.completed
data: {"type":"response.completed","sequence_number":4,"response":{"id":"resp_1","object":"response","status":"completed","output":[{"type":"function_call","id":"fc_1","call_id":"call_1","name":"web_search","arguments":"{\"query\":\"taipei\"}","status":"completed"}],"usage":{"input_tokens":50,"output_tokens":10,"total_tokens":60}}}`),
		sse(`event: response.created
data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_2","object":"response","status":"in_progress","output":[]}}`,
			`event: response.output_item.added
data: {"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[]}}`,
			`event: response.output_text.delta
data: {"type":"response.output_text.delta","sequence_number":2,"output_index":0,"item_id":"msg_1","content_index":0,"delta":"Taipei."}`,
			`event: response.output_item.done
data: {"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"Taipei."}]}}`,
			`event: response.completed
data: {"type":"response.completed","sequence_number":4,"response":{"id":"resp_2","object":"response","status":"completed","output":[{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"Taipei."}]}],"usage":{"input_tokens":80,"output_tokens":3,"total_tokens":83}}}`),
	}}
	w := run(t, "responses", `{"model":"m","stream":true,"input":"capital?","tools":[{"type":"web_search","search_context_size":"low"}]}`, Grant{Search: true}, e, &fakeBackend{})
	evs := events(t, w.Body.String())
	var names []string
	for i, ev := range evs {
		names = append(names, ev.name)
		if ev.data["sequence_number"] != float64(i) {
			t.Errorf("event %d (%s) numbered %v", i, ev.name, ev.data["sequence_number"])
		}
	}
	want := "response.created response.output_item.added response.web_search_call.in_progress response.web_search_call.searching " +
		"response.web_search_call.completed response.output_item.done response.output_item.added response.output_text.delta response.output_item.done response.completed"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("events:\n got %s\nwant %s", got, want)
	}
	done := evs[5].data["item"].(map[string]any)
	action := done["action"].(map[string]any)
	if done["type"] != "web_search_call" || action["query"] != "taipei" || len(action["sources"].([]any)) != 2 {
		t.Errorf("search item: %v", done)
	}
	if evs[6].data["output_index"] != 1.0 {
		t.Errorf("the message follows the search: %v", evs[6].data)
	}
	final := evs[9].data["response"].(map[string]any)
	output := final["output"].([]any)
	if final["id"] != "resp_1" || len(output) != 2 || output[0].(map[string]any)["type"] != "web_search_call" {
		t.Errorf("final response: %v", final)
	}
	if u := final["usage"].(map[string]any); u["input_tokens"] != 130.0 || u["total_tokens"] != 143.0 {
		t.Errorf("usage: %v", u)
	}
	input := e.bodies[1]["input"].([]any)
	if len(input) != 3 || input[2].(map[string]any)["type"] != "function_call_output" || input[2].(map[string]any)["call_id"] != "call_1" {
		t.Errorf("second request's input: %v", input)
	}
	if tools := e.bodies[0]["tools"].([]any); len(tools) != 1 || tools[0].(map[string]any)["type"] != "function" {
		t.Errorf("a member gets search only, as a function: %v", tools)
	}
}

func TestChatStream(t *testing.T) {
	chunk := func(id, delta string, finish string) string {
		f := "null"
		if finish != "" {
			f = `"` + finish + `"`
		}
		return `data: {"id":"` + id + `","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + f + `}]}`
	}
	e := &engine{replies: []func() *http.Response{
		sse(chunk("c1", `{"role":"assistant","content":""}`, ""),
			chunk("c1", `{"content":"Checking."}`, ""),
			chunk("c1", `{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"web_search","arguments":""}}]}`, ""),
			chunk("c1", `{"tool_calls":[{"index":0,"function":{"arguments":"{\"query\":\"taipei\"}"}}]}`, ""),
			chunk("c1", `{}`, "tool_calls"),
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":9,"total_tokens":49}}`,
			`data: [DONE]`),
		sse(chunk("c2", `{"role":"assistant","content":""}`, ""),
			chunk("c2", `{"content":"Taipei."}`, ""),
			chunk("c2", `{}`, "stop"),
			`data: {"id":"c2","object":"chat.completion.chunk","created":2,"model":"m","choices":[],"usage":{"prompt_tokens":90,"completion_tokens":2,"total_tokens":92}}`,
			`data: [DONE]`),
	}}
	w := run(t, "chat/completions", `{"model":"m","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"capital?"}],"web_search_options":{}}`,
		Grant{Search: true, Read: true}, e, &fakeBackend{})
	evs := events(t, w.Body.String())
	var text strings.Builder
	var finish any
	var usage map[string]any
	for _, ev := range evs {
		if ev.data == nil {
			continue
		}
		if ev.data["id"] != "c1" {
			t.Errorf("every chunk carries the first reply's id: %v", ev.data)
		}
		choices, _ := ev.data["choices"].([]any)
		if u, ok := ev.data["usage"].(map[string]any); ok {
			usage = u
		}
		if len(choices) == 0 {
			continue
		}
		c := choices[0].(map[string]any)
		d := c["delta"].(map[string]any)
		if d["tool_calls"] != nil {
			t.Errorf("our calls are not shown: %v", d)
		}
		if s, ok := d["content"].(string); ok {
			text.WriteString(s)
		}
		if c["finish_reason"] != nil {
			finish = c["finish_reason"]
		}
	}
	if text.String() != "Checking.\n\nTaipei." || finish != "stop" {
		t.Errorf("text %q finish %v", text.String(), finish)
	}
	if usage == nil || usage["prompt_tokens"] != 130.0 || usage["completion_tokens"] != 11.0 {
		t.Errorf("usage: %v", usage)
	}
	if evs[len(evs)-1].data != nil {
		t.Errorf("ends with [DONE]")
	}
	if tools := e.bodies[0]["tools"].([]any); len(tools) != 2 {
		t.Errorf("an administrator gets search and fetch: %v", tools)
	}
	if _, left := e.bodies[0]["web_search_options"]; left {
		t.Errorf("web_search_options goes to no engine")
	}
	msgs := e.bodies[1]["messages"].([]any)
	if len(msgs) != 3 || msgs[2].(map[string]any)["role"] != "tool" || msgs[1].(map[string]any)["content"] != "Checking." {
		t.Errorf("second request: %v", msgs)
	}
}

// A reply that calls the client's own tool goes back to the client.
func TestChatClientToolsGoBack(t *testing.T) {
	e := &engine{replies: []func() *http.Response{jsonReply(`{"id":"c","object":"chat.completion","created":1,"model":"m",
		"choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[
		{"id":"a","type":"function","function":{"name":"calc","arguments":"{}"}},
		{"id":"b","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"x\"}"}}]},"finish_reason":"tool_calls"}],
		"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}`)}}
	b := &fakeBackend{}
	w := run(t, "chat/completions", `{"model":"m","messages":[{"role":"user","content":"x"}],
		"tools":[{"type":"function","function":{"name":"calc","parameters":{}}},{"type":"web_search"}]}`, Grant{Search: true}, e, b)
	var reply map[string]any
	json.Unmarshal(w.Body.Bytes(), &reply)
	choice := reply["choices"].([]any)[0].(map[string]any)
	calls := choice["message"].(map[string]any)["tool_calls"].([]any)
	if len(calls) != 1 || calls[0].(map[string]any)["id"] != "a" || choice["finish_reason"] != "tool_calls" {
		t.Errorf("reply: %v", reply)
	}
	if len(e.bodies) != 1 || len(b.queries) != 0 {
		t.Errorf("one request, no search: %d %v", len(e.bodies), b.queries)
	}
}

func TestEngineRefusalIsRelayed(t *testing.T) {
	e := &engine{replies: []func() *http.Response{func() *http.Response {
		return &http.Response{StatusCode: 400, Status: "400 Bad Request", Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"bad"}}`))}
	}}}
	w := run(t, "chat/completions", `{"model":"m","stream":true,"messages":[],"web_search_options":{}}`, Grant{Search: true}, e, &fakeBackend{})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "bad") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestSearchFailureReachesTheModel(t *testing.T) {
	e := &engine{replies: []func() *http.Response{
		jsonReply(`{"id":"r","object":"response","output":[{"type":"function_call","call_id":"c","name":"web_search","arguments":"{\"query\":\"q\"}"}],"usage":{"input_tokens":1,"output_tokens":1}}`),
		jsonReply(`{"id":"r2","object":"response","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"sorry"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`),
	}}
	w := run(t, "responses", `{"model":"m","input":"q","tools":[{"type":"web_search_preview"}]}`, Grant{Search: true}, e, &fakeBackend{fail: true})
	var r map[string]any
	json.Unmarshal(w.Body.Bytes(), &r)
	out := r["output"].([]any)
	if out[0].(map[string]any)["status"] != "failed" {
		t.Errorf("the search shows as failed: %v", out)
	}
	sentOut := e.bodies[1]["input"].([]any)
	if !strings.Contains(sentOut[len(sentOut)-1].(map[string]any)["output"].(string), "searxng is down") {
		t.Errorf("the model is told why: %v", sentOut)
	}
}

func TestDomainFilter(t *testing.T) {
	f := filter{allowed: []string{"wikipedia.org", "github.com/noobbandi"}, blocked: []string{"de.wikipedia.org"}}
	for u, want := range map[string]bool{
		"https://en.wikipedia.org/wiki/X":    true,
		"https://wikipedia.org/":             true,
		"https://de.wikipedia.org/wiki/X":    false,
		"https://notwikipedia.org/":          false,
		"https://github.com/noobbandi/repo":  true,
		"https://github.com/someoneelse/rep": false,
	} {
		if got := f.admits(u); got != want {
			t.Errorf("%s: %v", u, got)
		}
	}
}

// The last request allowed is made without the web tools, so a model that
// keeps searching has to answer.
func TestTurnsAreBounded(t *testing.T) {
	var replies []func() *http.Response
	for i := 0; i < maxTurns; i++ {
		replies = append(replies, jsonReply(`{"id":"c","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"x","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"again\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}
	e := &engine{replies: replies}
	run(t, "chat/completions", `{"model":"m","messages":[{"role":"user","content":"x"}],"web_search_options":{}}`, Grant{Search: true}, e, &fakeBackend{})
	if len(e.bodies) != maxTurns {
		t.Fatalf("%d requests", len(e.bodies))
	}
	if _, has := e.bodies[maxTurns-1]["tools"]; has {
		t.Errorf("the last request has no tools: %v", e.bodies[maxTurns-1]["tools"])
	}
}

// TenkStack's own names work in every format, with or without a version,
// and say exactly which tool they mean: ts_web_search does not read pages
// even for an administrator, and ts_web_fetch is refused to a member.
func TestTenkStackNames(t *testing.T) {
	admin, member := Grant{true, true}, Grant{Search: true}
	for _, c := range []struct {
		path, body   string
		grant        Grant
		search, read bool
		refused      bool
	}{
		{"messages", `{"messages":[],"tools":[{"type":"ts_web_search_20261224","name":"web_search","max_uses":2}]}`, member, true, false, false},
		{"messages", `{"messages":[],"tools":[{"type":"ts_web_search"},{"type":"ts_web_fetch"}]}`, admin, true, true, false},
		{"messages", `{"messages":[],"tools":[{"type":"ts_web_fetch"}]}`, member, false, false, true},
		{"responses", `{"input":"q","tools":[{"type":"ts_web_search"}]}`, admin, true, false, false},
		{"responses", `{"input":"q","tools":[{"type":"ts_web_search"},{"type":"ts_web_fetch_20261224"}]}`, admin, true, true, false},
		{"responses", `{"input":"q","tools":[{"type":"ts_web_fetch"}]}`, member, false, false, true},
		{"chat/completions", `{"messages":[],"tools":[{"type":"ts_web_search"}]}`, admin, true, false, false},
		{"chat/completions", `{"messages":[],"tools":[{"type":"ts_web_fetch"}]}`, admin, false, true, false},
		{"chat/completions", `{"messages":[],"web_search_options":{}}`, admin, true, true, false},
	} {
		p, err := Prepare(c.path, []byte(c.body), c.grant)
		if c.refused {
			if r, ok := err.(*Refusal); !ok || r.Status != http.StatusForbidden {
				t.Errorf("%s %s: want 403, got %v", c.path, c.body, err)
			}
			continue
		}
		if err != nil || p == nil || p.search != c.search || p.read != c.read {
			t.Errorf("%s %s: %+v %v", c.path, c.body, p, err)
			continue
		}
		if c.path == "messages" && c.search && p.maxSearch != 0 && p.maxSearch != 2 {
			t.Errorf("max_uses: %d", p.maxSearch)
		}
	}
}
