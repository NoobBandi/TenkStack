package webtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
)

// prepareResponses takes OpenAI's web_search tool out of a /v1/responses
// request and puts function tools in its place. OpenAI's search also opens
// pages, so an administrator's key gets web_fetch with it.
func prepareResponses(payload map[string]any, grant Grant) (*Plan, error) {
	tools, _ := payload["tools"].([]any)
	p := &Plan{format: formatResponses, payload: payload, limit: contextLimit(nil)}
	var kept []any
	var names []string
	implied := false
	for _, t := range tools {
		m := obj(t)
		typ, _ := m["type"].(string)
		switch hosted(typ) {
		case searchTool:
			p.search = true
			implied = implied || impliesFetch(typ)
			p.limit = contextLimit(m["search_context_size"])
			p.searchFilter.allowed = domains(obj(m["filters"])["allowed_domains"])
			continue
		case fetchTool:
			p.read = true
			continue
		}
		kept = append(kept, t)
		if n, _ := m["name"].(string); n != "" {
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
	p.readFilter = p.searchFilter
	for _, s := range p.specs() {
		kept = append(kept, map[string]any{"type": "function", "name": s.name, "description": s.description, "parameters": s.params})
	}
	payload["tools"] = kept
	if tc := obj(payload["tool_choice"]); tc != nil {
		if typ, _ := tc["type"].(string); hosted(typ) == searchTool {
			payload["tool_choice"] = map[string]any{"type": "function", "name": searchTool}
		}
	}
	// The searches of earlier replies come back as web_search_call items,
	// which no engine reads; what the model concluded from them is in the
	// messages after them.
	switch input := payload["input"].(type) {
	case string:
		payload["input"] = []any{map[string]any{"type": "message", "role": "user", "content": input}}
	case []any:
		var keep []any
		for _, item := range input {
			if obj(item)["type"] != "web_search_call" {
				keep = append(keep, item)
			}
		}
		payload["input"] = keep
	}
	return p, nil
}

func newID(prefix string) string {
	b := make([]byte, 16)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// searchItem is a call of ours as the Responses API shows one.
func searchItem(o outcome, id, status string) map[string]any {
	action := map[string]any{"type": "search", "query": o.query}
	if o.call.name == fetchTool {
		action = map[string]any{"type": "open_page", "url": o.url}
	} else if status != "in_progress" {
		sources := []any{}
		for _, h := range o.hits {
			sources = append(sources, map[string]any{"type": "url", "url": hitURL(h)})
		}
		action["sources"] = sources
	}
	return map[string]any{"type": "web_search_call", "id": id, "status": status, "action": action}
}

// pending is a call's outcome before it runs: the query or URL is all the
// client can be shown yet.
func pending(c call) outcome {
	o := outcome{call: c}
	args := obj(decode([]byte(c.args)))
	o.query, _ = args["query"].(string)
	o.url, _ = args["url"].(string)
	return o
}

type responsesTurn struct {
	items    []any // the output, as the engine wrote it
	ours     []call
	theirs   bool
	response map[string]any
	done     string // the closing event's type
}

func (p *Plan) runResponses(ctx context.Context, w http.ResponseWriter) {
	out := newSink(w)
	var id string
	var shown []any
	var usage map[string]any
	var in, outTok int64
	seq := int64(0)
	emit := func(typ string, d map[string]any) {
		d["type"], d["sequence_number"] = typ, seq
		seq++
		out.event(typ, d)
	}
	var last responsesTurn
	for turn := 0; ; turn++ {
		if turn == maxTurns-1 {
			p.dropTools()
		}
		resp, err := p.post(ctx)
		if err != nil {
			p.responsesFail(w, out, emit, http.StatusBadGateway, "engine unreachable: "+err.Error())
			return
		}
		if resp.StatusCode != http.StatusOK || (p.stream && !isStream(resp)) {
			if turn == 0 && !out.started {
				relay(w, resp)
			} else {
				p.responsesFail(w, out, emit, http.StatusBadGateway, "the engine refused a follow-up request: HTTP "+resp.Status)
			}
			resp.Body.Close()
			return
		}
		var t responsesTurn
		var visible []any
		if p.stream {
			t, visible, err = p.responsesStreamTurn(resp, emit, turn == 0, len(shown))
		} else {
			t, visible, err = p.responsesJSONTurn(resp)
		}
		resp.Body.Close()
		if err != nil {
			if err != errUpstream {
				p.responsesFail(w, out, emit, http.StatusBadGateway, err.Error())
			}
			return
		}
		if id == "" {
			id, _ = t.response["id"].(string)
		}
		u := obj(t.response["usage"])
		in, outTok = in+num(u["input_tokens"]), outTok+num(u["output_tokens"])
		if u != nil {
			usage = u
		}
		shown = append(shown, visible...)
		last = t
		if len(t.ours) == 0 || p.toolsDropped {
			break
		}
		var outputs []any
		for _, c := range t.ours {
			itemID := newID("ws_")
			index := len(shown)
			if p.stream {
				emit("response.output_item.added", map[string]any{"output_index": index, "item": searchItem(pending(c), itemID, "in_progress")})
				emit("response.web_search_call.in_progress", map[string]any{"output_index": index, "item_id": itemID})
				emit("response.web_search_call.searching", map[string]any{"output_index": index, "item_id": itemID})
			}
			o := p.exec(ctx, c)
			status := "completed"
			if o.code != "" {
				status = "failed"
			}
			item := searchItem(o, itemID, status)
			if p.stream {
				emit("response.web_search_call.completed", map[string]any{"output_index": index, "item_id": itemID})
				emit("response.output_item.done", map[string]any{"output_index": index, "item": item})
			}
			shown = append(shown, item)
			outputs = append(outputs, map[string]any{"type": "function_call_output", "call_id": c.id, "output": o.text})
		}
		if t.theirs {
			break
		}
		input, _ := p.payload["input"].([]any)
		p.payload["input"] = append(append(input, t.items...), outputs...)
		p.unforce()
	}
	final := last.response
	if final == nil {
		final = map[string]any{"object": "response", "status": "completed"}
	}
	final["id"], final["output"] = id, shown
	if shown == nil {
		final["output"] = []any{}
	}
	sum := map[string]any{}
	for k, v := range usage {
		sum[k] = v
	}
	sum["input_tokens"], sum["output_tokens"], sum["total_tokens"] = in, outTok, in+outTok
	final["usage"] = sum
	if p.stream {
		done := last.done
		if done == "" {
			done = "response.completed"
		}
		emit(done, map[string]any{"response": final})
		return
	}
	writeJSON(w, final)
}

func (p *Plan) responsesFail(w http.ResponseWriter, out *sink, emit func(string, map[string]any), status int, message string) {
	if p.stream && out.started {
		emit("error", map[string]any{"message": message, "code": nil, "param": nil})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeBody(w, errorBody(formatResponses, status, message))
}

// split sorts a reply's output into what the client is shown and the calls
// of ours, which it is shown as web_search_call items instead.
func (p *Plan) split(items []any, t *responsesTurn) (visible []any) {
	for _, item := range items {
		m := obj(item)
		if m["type"] == "function_call" {
			name, _ := m["name"].(string)
			if p.isOurs(name) {
				id, _ := m["call_id"].(string)
				args, _ := m["arguments"].(string)
				t.ours = append(t.ours, call{id, name, args})
				continue
			}
			t.theirs = true
		}
		visible = append(visible, item)
	}
	return visible
}

func (p *Plan) responsesJSONTurn(resp *http.Response) (responsesTurn, []any, error) {
	var t responsesTurn
	r, err := decodeJSON(resp)
	if err != nil {
		return t, nil, err
	}
	t.response = r
	t.items, _ = r["output"].([]any)
	return t, p.split(t.items, &t), nil
}

// responsesStreamTurn passes one streamed reply on with its output indexes
// renumbered after what was sent before, the events of calls of ours
// held back, and its opening events sent for the first reply only.
func (p *Plan) responsesStreamTurn(resp *http.Response, emit func(string, map[string]any), first bool, base int) (responsesTurn, []any, error) {
	var t responsesTurn
	index := map[int]int{} // the engine's output index -> the client's
	hidden := map[int]bool{}
	done := map[int]any{}
	var order []int
	next := base
	var failure error
	err := readEvents(resp.Body, func(ev event) (bool, error) {
		d := obj(decode(ev.data))
		if d == nil {
			return false, nil
		}
		typ, _ := d["type"].(string)
		if typ == "" {
			typ = ev.name
		}
		switch typ {
		case "response.created", "response.in_progress":
			if t.response == nil {
				t.response = obj(d["response"])
			}
			if first {
				emit(typ, d)
			}
			return false, nil
		case "response.completed", "response.incomplete", "response.failed":
			t.response, t.done = obj(d["response"]), typ
			return true, nil
		case "error":
			emit(typ, d)
			failure = errUpstream
			return true, nil
		}
		raw, has := d["output_index"]
		if !has {
			emit(typ, d)
			return false, nil
		}
		i := int(num(raw))
		if typ == "response.output_item.added" {
			order = append(order, i)
			item := obj(d["item"])
			if item["type"] == "function_call" {
				if name, _ := item["name"].(string); p.isOurs(name) {
					hidden[i] = true
				}
			}
			if !hidden[i] {
				index[i] = next
				next++
			}
		}
		if typ == "response.output_item.done" {
			done[i] = d["item"]
		}
		if hidden[i] {
			return false, nil
		}
		if j, ok := index[i]; ok {
			d["output_index"] = j
		}
		emit(typ, d)
		return false, nil
	})
	if failure != nil {
		return t, nil, failure
	}
	if err != nil {
		return t, nil, err
	}
	if t.response == nil {
		t.response = map[string]any{"object": "response", "status": "completed"}
	}
	// The closing event's output is the reply's whole; the items' own done
	// events stand in for an engine that leaves it empty.
	t.items, _ = t.response["output"].([]any)
	if len(t.items) == 0 {
		for _, i := range order {
			if item, ok := done[i]; ok {
				t.items = append(t.items, item)
			}
		}
	}
	return t, p.split(t.items, &t), nil
}
