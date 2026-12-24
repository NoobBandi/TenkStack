package webtools

import (
	"context"
	"net/http"
	"sort"
	"strings"
)

// prepareChat takes OpenAI's web_search_options -- and a web_search entry in
// tools, which some clients send instead -- out of a chat completion
// request and puts function tools in their place. Like OpenAI's search
// models, the client sees only the answer, not the searches.
func prepareChat(payload map[string]any, grant Grant) (*Plan, error) {
	p := &Plan{format: formatChat, payload: payload, limit: contextLimit(nil)}
	if opts, ok := payload["web_search_options"]; ok {
		p.search = true
		p.limit = contextLimit(obj(opts)["search_context_size"])
		delete(payload, "web_search_options")
	}
	tools, _ := payload["tools"].([]any)
	implied := p.search
	var kept []any
	var names []string
	for _, t := range tools {
		m := obj(t)
		typ, _ := m["type"].(string)
		if hosted(typ) == fetchTool {
			p.read = true
			continue
		}
		if hosted(typ) == searchTool {
			p.search = true
			implied = implied || impliesFetch(typ)
			if size, ok := m["search_context_size"]; ok {
				p.limit = contextLimit(size)
			}
			continue
		}
		kept = append(kept, t)
		if n, _ := obj(m["function"])["name"].(string); n != "" {
			names = append(names, n)
		}
	}
	if !p.search && !p.read {
		return nil, nil
	}
	if err := p.refuse(grant, names); err != nil {
		return nil, err
	}
	p.read = p.read || (implied && grant.Read)
	for _, s := range p.specs() {
		kept = append(kept, map[string]any{"type": "function",
			"function": map[string]any{"name": s.name, "description": s.description, "parameters": s.params}})
	}
	payload["tools"] = kept
	if tc := obj(payload["tool_choice"]); tc != nil {
		if typ, _ := tc["type"].(string); hosted(typ) == searchTool {
			payload["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": searchTool}}
		}
	}
	// The usage of every reply is added up, so the engine is asked for it
	// whatever the client asked for.
	if stream, _ := payload["stream"].(bool); stream {
		opts := obj(payload["stream_options"])
		if opts == nil {
			opts = map[string]any{}
		}
		p.usageAsked, _ = opts["include_usage"].(bool)
		opts["include_usage"] = true
		payload["stream_options"] = opts
	}
	return p, nil
}

type chatCall struct {
	id, name string
	args     strings.Builder
}

type chatTurn struct {
	content   string
	reasoning map[string]string // by the field the engine used
	calls     []call
	ours      []call
	theirs    []call
	finish    any
	in, out   int64
	reply     map[string]any // a non-streamed reply
}

func (t *chatTurn) sort(p *Plan) {
	for _, c := range t.calls {
		if p.isOurs(c.name) {
			t.ours = append(t.ours, c)
		} else {
			t.theirs = append(t.theirs, c)
		}
	}
}

var reasoningKeys = []string{"reasoning_content", "reasoning"}

func (p *Plan) runChat(ctx context.Context, w http.ResponseWriter) {
	out := newSink(w)
	head := map[string]any{} // id, created and model of the first reply, kept for all
	var in, outTok int64
	var content []string
	reasoning := map[string][]string{}
	var last chatTurn
	wrote := false // whether text has gone to the client, for the break between replies
	for turn := 0; ; turn++ {
		if turn == maxTurns-1 {
			p.dropTools()
		}
		resp, err := p.post(ctx)
		if err != nil {
			p.chatFail(w, out, http.StatusBadGateway, "engine unreachable: "+err.Error())
			return
		}
		if resp.StatusCode != http.StatusOK || (p.stream && !isStream(resp)) {
			if turn == 0 && !out.started {
				relay(w, resp)
			} else {
				p.chatFail(w, out, http.StatusBadGateway, "the engine refused a follow-up request: HTTP "+resp.Status)
			}
			resp.Body.Close()
			return
		}
		var t chatTurn
		if p.stream {
			t, err = p.chatStreamTurn(resp, out, head, turn == 0, &wrote)
		} else {
			t, err = p.chatJSONTurn(resp)
			if turn == 0 {
				for _, k := range []string{"id", "created", "model"} {
					head[k] = t.reply[k]
				}
			}
		}
		resp.Body.Close()
		if err != nil {
			if err != errUpstream {
				p.chatFail(w, out, http.StatusBadGateway, err.Error())
			}
			return
		}
		t.sort(p)
		in, outTok = in+t.in, outTok+t.out
		if t.content != "" {
			content = append(content, t.content)
		}
		for k, v := range t.reasoning {
			if v != "" {
				reasoning[k] = append(reasoning[k], v)
			}
		}
		last = t
		// A reply that calls the client's tools goes back to the client;
		// the calls of ours beside them are dropped, since this API has no
		// way to show their results.
		if len(t.ours) == 0 || len(t.theirs) > 0 || p.toolsDropped {
			break
		}
		var calls []any
		for _, c := range t.ours {
			calls = append(calls, map[string]any{"id": c.id, "type": "function",
				"function": map[string]any{"name": c.name, "arguments": c.args}})
		}
		var said any
		if t.content != "" {
			said = t.content
		}
		msgs, _ := p.payload["messages"].([]any)
		msgs = append(msgs, map[string]any{"role": "assistant", "content": said, "tool_calls": calls})
		for _, c := range t.ours {
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": c.id, "content": p.exec(ctx, c).text})
		}
		p.payload["messages"] = msgs
		p.unforce()
	}
	finish := last.finish
	var theirs []any
	for i, c := range last.theirs {
		theirs = append(theirs, map[string]any{"index": i, "id": c.id, "type": "function",
			"function": map[string]any{"name": c.name, "arguments": c.args}})
	}
	if len(theirs) > 0 {
		finish = "tool_calls"
	} else if finish == "tool_calls" {
		finish = "stop"
	}
	usage := map[string]any{"prompt_tokens": in, "completion_tokens": outTok, "total_tokens": in + outTok}
	chunk := func(choices []any) map[string]any {
		c := map[string]any{"object": "chat.completion.chunk", "choices": choices}
		for k, v := range head {
			c[k] = v
		}
		return c
	}
	if p.stream {
		if len(theirs) > 0 {
			out.data(chunk([]any{map[string]any{"index": 0, "delta": map[string]any{"tool_calls": theirs}, "finish_reason": nil}}))
		}
		out.data(chunk([]any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}))
		if p.usageAsked {
			c := chunk([]any{})
			c["usage"] = usage
			out.data(c)
		}
		out.write([]byte("data: [DONE]\n\n"))
		return
	}
	reply := last.reply
	for k, v := range head {
		reply[k] = v
	}
	choices, _ := reply["choices"].([]any)
	if len(choices) == 0 {
		choices = []any{map[string]any{"index": 0}}
		reply["choices"] = choices
	}
	choice := obj(choices[0])
	msg := obj(choice["message"])
	if msg == nil {
		msg = map[string]any{"role": "assistant"}
		choice["message"] = msg
	}
	msg["content"] = strings.Join(content, "\n\n")
	if len(content) == 0 {
		msg["content"] = nil
	}
	for k, v := range reasoning {
		msg[k] = strings.Join(v, "\n\n")
	}
	if len(theirs) > 0 {
		msg["tool_calls"] = theirs
	} else {
		delete(msg, "tool_calls")
	}
	choice["finish_reason"] = finish
	reply["usage"] = usage
	writeJSON(w, reply)
}

func (p *Plan) chatFail(w http.ResponseWriter, out *sink, status int, message string) {
	if p.stream && out.started {
		out.data(errorBody(formatChat, status, message))
		out.write([]byte("data: [DONE]\n\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeBody(w, errorBody(formatChat, status, message))
}

func (p *Plan) chatJSONTurn(resp *http.Response) (chatTurn, error) {
	t := chatTurn{reasoning: map[string]string{}}
	r, err := decodeJSON(resp)
	if err != nil {
		return t, err
	}
	t.reply = r
	u := obj(r["usage"])
	t.in, t.out = num(u["prompt_tokens"]), num(u["completion_tokens"])
	choices, _ := r["choices"].([]any)
	if len(choices) == 0 {
		return t, nil
	}
	choice := obj(choices[0])
	t.finish = choice["finish_reason"]
	msg := obj(choice["message"])
	t.content = str(msg["content"])
	for _, k := range reasoningKeys {
		if s := str(msg[k]); s != "" {
			t.reasoning[k] = s
		}
	}
	calls, _ := msg["tool_calls"].([]any)
	for _, rc := range calls {
		c := obj(rc)
		fn := obj(c["function"])
		t.calls = append(t.calls, call{str(c["id"]), str(fn["name"]), str(fn["arguments"])})
	}
	return t, nil
}

// chatStreamTurn passes on the text and reasoning of one streamed reply
// under the first reply's id, and holds back its tool calls, its finish
// and its usage, which belong to the end of the whole answer.
func (p *Plan) chatStreamTurn(resp *http.Response, out *sink, head map[string]any, first bool, wrote *bool) (chatTurn, error) {
	t := chatTurn{reasoning: map[string]string{}}
	calls := map[int]*chatCall{}
	var content strings.Builder
	gap := *wrote // a break goes before this reply's first text
	var failure error
	err := readEvents(resp.Body, func(ev event) (bool, error) {
		if string(ev.data) == "[DONE]" {
			return true, nil
		}
		c := obj(decode(ev.data))
		if c == nil {
			return false, nil
		}
		if e := c["error"]; e != nil {
			out.data(c)
			failure = errUpstream
			return true, nil
		}
		if first && len(head) == 0 {
			for _, k := range []string{"id", "created", "model"} {
				head[k] = c[k]
			}
		}
		if u := obj(c["usage"]); u != nil {
			t.in, t.out = num(u["prompt_tokens"]), num(u["completion_tokens"])
		}
		choices, _ := c["choices"].([]any)
		if len(choices) == 0 {
			return false, nil
		}
		choice := obj(choices[0])
		if f := choice["finish_reason"]; f != nil {
			t.finish = f
		}
		delta := obj(choice["delta"])
		if delta == nil {
			return false, nil
		}
		if list, ok := delta["tool_calls"].([]any); ok {
			for _, rc := range list {
				tc := obj(rc)
				i := int(num(tc["index"]))
				cc := calls[i]
				if cc == nil {
					cc = &chatCall{}
					calls[i] = cc
				}
				if id := str(tc["id"]); id != "" {
					cc.id = id
				}
				fn := obj(tc["function"])
				if n := str(fn["name"]); n != "" {
					cc.name = n
				}
				cc.args.WriteString(str(fn["arguments"]))
			}
			delete(delta, "tool_calls")
		}
		text := str(delta["content"])
		content.WriteString(text)
		said := text != ""
		for _, k := range reasoningKeys {
			if s := str(delta[k]); s != "" {
				t.reasoning[k] += s
				said = true
			}
		}
		if !first {
			delete(delta, "role")
		}
		if !said && (delta["role"] == nil || !first) {
			return false, nil
		}
		if text != "" && gap {
			delta["content"] = "\n\n" + text
			gap = false
		}
		if text != "" {
			*wrote = true
		}
		choice["finish_reason"] = nil
		delete(c, "usage")
		for k, v := range head {
			c[k] = v
		}
		out.data(c)
		return false, nil
	})
	if failure != nil {
		return t, failure
	}
	if err != nil {
		return t, err
	}
	t.content = content.String()
	keys := make([]int, 0, len(calls))
	for i := range calls {
		keys = append(keys, i)
	}
	sort.Ints(keys)
	for _, i := range keys {
		cc := calls[i]
		t.calls = append(t.calls, call{cc.id, cc.name, cc.args.String()})
	}
	return t, nil
}
