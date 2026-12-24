package webtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// prepareMessages takes Claude's web_search_* and web_fetch_* server tools
// out of a /v1/messages request and puts function tools in their place.
func prepareMessages(payload map[string]any, grant Grant) (*Plan, error) {
	tools, _ := payload["tools"].([]any)
	p := &Plan{format: formatMessages, payload: payload, limit: 8}
	var kept []any
	var names []string
	for _, t := range tools {
		m := obj(t)
		typ, _ := m["type"].(string)
		switch {
		case strings.HasPrefix(typ, "web_search_"):
			p.search = true
			p.maxSearch = int(num(m["max_uses"]))
			p.searchFilter = filter{domains(m["allowed_domains"]), domains(m["blocked_domains"])}
		case strings.HasPrefix(typ, "web_fetch_"):
			p.read = true
			p.maxRead = int(num(m["max_uses"]))
			p.readFilter = filter{domains(m["allowed_domains"]), domains(m["blocked_domains"])}
			if n := num(m["max_content_tokens"]); n > 0 {
				p.readChars = int(n) * 2 // about two characters a token, between English and Chinese
			}
		default:
			kept = append(kept, t)
			if n, _ := m["name"].(string); n != "" {
				names = append(names, n)
			}
		}
	}
	if !p.search && !p.read {
		return nil, nil
	}
	if err := p.refuse(grant, names); err != nil {
		return nil, err
	}
	for _, s := range p.specs() {
		kept = append(kept, map[string]any{"name": s.name, "description": s.description, "input_schema": s.params})
	}
	payload["tools"] = kept
	if msgs, ok := payload["messages"].([]any); ok {
		payload["messages"] = messagesForEngine(msgs)
	}
	return p, nil
}

// messagesForEngine turns the server-tool blocks of earlier replies, which
// the client sends back as they were shown to it, into the tool_use and
// tool_result pairs the engine understands. Claude keeps a search and its
// result inside the assistant's turn; the engine needs the result in a user
// turn after it, so an assistant turn is cut at each result.
func messagesForEngine(msgs []any) []any {
	found := false
	for _, raw := range msgs {
		if m := obj(raw); m != nil && m["role"] == "assistant" {
			if content, ok := m["content"].([]any); ok && hasServerBlocks(content) {
				found = true
			}
		}
	}
	if !found {
		return msgs
	}
	var out []any
	push := func(role string, content any) {
		blocks := asBlocks(content)
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 {
			if last := obj(out[n-1]); last != nil && last["role"] == role {
				last["content"] = append(asBlocks(last["content"]), blocks...)
				return
			}
		}
		out = append(out, map[string]any{"role": role, "content": content})
	}
	for _, raw := range msgs {
		m := obj(raw)
		role, _ := m["role"].(string)
		content, isList := m["content"].([]any)
		if role == "" {
			out = append(out, raw)
			continue
		}
		if role != "assistant" || !isList || !hasServerBlocks(content) {
			push(role, m["content"])
			continue
		}
		var cur, results []any
		flush := func() {
			if len(results) > 0 {
				push("assistant", cur)
				push("user", results)
				cur, results = nil, nil
			}
		}
		for _, rb := range content {
			b := obj(rb)
			switch b["type"] {
			case "server_tool_use":
				flush()
				cur = append(cur, map[string]any{"type": "tool_use", "id": b["id"], "name": b["name"], "input": orEmpty(b["input"])})
			case "web_search_tool_result", "web_fetch_tool_result":
				results = append(results, map[string]any{"type": "tool_result", "tool_use_id": b["tool_use_id"], "content": resultText(b)})
			default:
				flush()
				cur = append(cur, rb)
			}
		}
		push("assistant", cur)
		push("user", results)
	}
	return out
}

func hasServerBlocks(content []any) bool {
	for _, b := range content {
		switch obj(b)["type"] {
		case "server_tool_use", "web_search_tool_result", "web_fetch_tool_result":
			return true
		}
	}
	return false
}

// asBlocks is a message's content as a list of blocks, so two turns of the
// same role can be joined.
func asBlocks(v any) []any {
	switch c := v.(type) {
	case []any:
		return c
	case string:
		return []any{map[string]any{"type": "text", "text": c}}
	}
	return nil
}

func orEmpty(v any) any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

// resultText is what the model read of a result the client sent back.
// The snippets travel in encrypted_content, which this proxy wrote.
func resultText(b map[string]any) string {
	switch c := b["content"].(type) {
	case []any:
		if len(c) == 0 {
			return "No results."
		}
		var parts []string
		for i, item := range c {
			r := obj(item)
			title, _ := r["title"].(string)
			u, _ := r["url"].(string)
			lines := []string{"[" + strconv.Itoa(i+1) + "] " + title, "    " + u}
			if enc, _ := r["encrypted_content"].(string); enc != "" {
				if s := decodeSnippet(enc); s != "" {
					lines = append(lines, "    "+s)
				}
			}
			parts = append(parts, strings.Join(lines, "\n"))
		}
		return strings.Join(parts, "\n\n")
	case map[string]any:
		if code, _ := c["error_code"].(string); code != "" {
			return "The tool failed: " + code
		}
		doc := obj(c["content"])
		src := obj(doc["source"])
		u, _ := c["url"].(string)
		title, _ := doc["title"].(string)
		data, _ := src["data"].(string)
		head := u
		if title != "" {
			head = title + "\n" + u
		}
		return head + "\n\n" + data
	}
	return ""
}

// serverID is the id a call of ours is shown under: Claude's server tool
// calls carry srvtoolu_, the client's own toolu_.
func serverID(id any) string {
	s, _ := id.(string)
	return "srvtoolu_" + strings.TrimPrefix(s, "toolu_")
}

func (p *Plan) messagesResult(o outcome) map[string]any {
	id := serverID(o.call.id)
	if o.call.name == searchTool {
		if o.code != "" {
			return map[string]any{"type": "web_search_tool_result", "tool_use_id": id,
				"content": map[string]any{"type": "web_search_tool_result_error", "error_code": o.code}}
		}
		list := []any{}
		for _, h := range o.hits {
			r := map[string]any{"type": "web_search_result", "url": hitURL(h), "title": h.Title,
				"encrypted_content": encodeSnippet(h.Snippet), "page_age": nil}
			if s, ok := h.Published.(string); ok && s != "" {
				r["page_age"] = s
			}
			list = append(list, r)
		}
		return map[string]any{"type": "web_search_tool_result", "tool_use_id": id, "content": list}
	}
	if o.code != "" {
		return map[string]any{"type": "web_fetch_tool_result", "tool_use_id": id,
			"content": map[string]any{"type": "web_fetch_tool_error", "error_code": o.code}}
	}
	text, _ := o.page["text"].(string)
	title, _ := o.page["title"].(string)
	u, _ := o.page["url"].(string)
	if u == "" {
		u = o.url
	}
	return map[string]any{"type": "web_fetch_tool_result", "tool_use_id": id, "content": map[string]any{
		"type": "web_fetch_result", "url": u, "retrieved_at": time.Now().UTC().Format(time.RFC3339),
		"content": map[string]any{"type": "document", "title": title,
			"source": map[string]any{"type": "text", "media_type": "text/plain", "data": text}},
	}}
}

// messagesTurn is one reply of the engine's.
type messagesTurn struct {
	message map[string]any // the reply without its content
	blocks  []any          // its content, as the engine wrote it
	shown   []any          // its content, as the client is shown it
	ours    []call
	theirs  bool
	stop    any
	stopSeq any
	in, out int64
}

func (p *Plan) runMessages(ctx context.Context, w http.ResponseWriter) {
	out := newSink(w)
	var first map[string]any
	var shown []any
	var in, outTok int64
	var stop, stopSeq any
	next := 0
	for turn := 0; ; turn++ {
		if turn == maxTurns-1 {
			p.dropTools()
		}
		resp, err := p.post(ctx)
		if err != nil {
			p.messagesFail(w, out, http.StatusBadGateway, "engine unreachable: "+err.Error())
			return
		}
		if resp.StatusCode != http.StatusOK || (p.stream && !isStream(resp)) {
			if !out.started && first == nil {
				relay(w, resp)
			} else {
				p.messagesFail(w, out, http.StatusBadGateway, "the engine refused a follow-up request: HTTP "+resp.Status)
			}
			resp.Body.Close()
			return
		}
		var t messagesTurn
		if p.stream {
			t, err = p.messagesStreamTurn(resp, out, turn == 0, next)
		} else {
			t, err = p.messagesJSONTurn(resp)
		}
		resp.Body.Close()
		if err != nil {
			if err != errUpstream {
				p.messagesFail(w, out, http.StatusBadGateway, err.Error())
			}
			return
		}
		if first == nil {
			first = t.message
		}
		in, outTok = in+t.in, outTok+t.out
		stop, stopSeq = t.stop, t.stopSeq
		shown = append(shown, t.shown...)
		next += len(t.blocks)
		if len(t.ours) == 0 || t.stop != "tool_use" {
			break
		}
		if p.toolsDropped {
			stop = "end_turn" // a call made without the tool offered goes unanswered
			break
		}
		var results []any
		for _, c := range t.ours {
			o := p.exec(ctx, c)
			block := p.messagesResult(o)
			if p.stream {
				out.event("content_block_start", map[string]any{"type": "content_block_start", "index": next, "content_block": block})
				out.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": next})
			}
			shown = append(shown, block)
			next++
			r := map[string]any{"type": "tool_result", "tool_use_id": c.id, "content": o.text}
			if o.code != "" {
				r["is_error"] = true
			}
			results = append(results, r)
		}
		if t.theirs {
			break // the client runs its own calls; ours are answered above
		}
		msgs, _ := p.payload["messages"].([]any)
		p.payload["messages"] = append(msgs,
			map[string]any{"role": "assistant", "content": t.blocks},
			map[string]any{"role": "user", "content": results})
		p.unforce()
	}
	usage := map[string]any{"input_tokens": in, "output_tokens": outTok,
		"server_tool_use": map[string]any{"web_search_requests": p.searches, "web_fetch_requests": p.reads}}
	if p.stream {
		out.event("message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": stop, "stop_sequence": stopSeq}, "usage": usage})
		out.event("message_stop", map[string]any{"type": "message_stop"})
		return
	}
	first["content"] = shown
	first["stop_reason"], first["stop_sequence"] = stop, stopSeq
	first["usage"] = usage
	writeJSON(w, first)
}

func (p *Plan) messagesFail(w http.ResponseWriter, out *sink, status int, message string) {
	if p.stream && out.started {
		out.event("error", errorBody(formatMessages, status, message))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeBody(w, errorBody(formatMessages, status, message))
}

func (p *Plan) messagesJSONTurn(resp *http.Response) (messagesTurn, error) {
	var t messagesTurn
	msg, err := decodeJSON(resp)
	if err != nil {
		return t, err
	}
	t.blocks, _ = msg["content"].([]any)
	for _, rb := range t.blocks {
		b := obj(rb)
		if b["type"] == "tool_use" {
			name, _ := b["name"].(string)
			if p.isOurs(name) {
				id, _ := b["id"].(string)
				t.ours = append(t.ours, call{id, name, marshal(orEmpty(b["input"]))})
				t.shown = append(t.shown, map[string]any{"type": "server_tool_use", "id": serverID(id), "name": name, "input": orEmpty(b["input"])})
				continue
			}
			t.theirs = true
		}
		t.shown = append(t.shown, rb)
	}
	u := obj(msg["usage"])
	t.in, t.out = num(u["input_tokens"]), num(u["output_tokens"])
	t.stop, t.stopSeq = msg["stop_reason"], msg["stop_sequence"]
	delete(msg, "content")
	t.message = msg
	return t, nil
}

// messagesStreamTurn passes one streamed reply on, its block indexes moved
// past the blocks already sent, the calls of ours shown as server tool
// calls, and its opening and closing events held back: the client gets one
// message, however many replies make it.
func (p *Plan) messagesStreamTurn(resp *http.Response, out *sink, first bool, base int) (messagesTurn, error) {
	var t messagesTurn
	type open struct {
		block map[string]any
		input strings.Builder
		ours  bool
	}
	blocks := map[int]*open{}
	var order []int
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
		case "message_start":
			m := obj(d["message"])
			u := obj(m["usage"])
			t.in, t.out = num(u["input_tokens"]), num(u["output_tokens"])
			t.message = map[string]any{}
			for k, v := range m {
				if k != "content" {
					t.message[k] = v
				}
			}
			if first {
				out.event(typ, d)
			}
		case "content_block_start":
			i := int(num(d["index"]))
			cb := obj(d["content_block"])
			o := &open{block: map[string]any{}}
			for k, v := range cb {
				o.block[k] = v
			}
			if cb["type"] == "tool_use" {
				name, _ := cb["name"].(string)
				if p.isOurs(name) {
					o.ours = true
					d["content_block"] = map[string]any{"type": "server_tool_use", "id": serverID(cb["id"]), "name": name, "input": map[string]any{}}
				} else {
					t.theirs = true
				}
			}
			if _, seen := blocks[i]; !seen {
				order = append(order, i)
			}
			blocks[i] = o
			d["index"] = base + i
			out.event(typ, d)
		case "content_block_delta":
			i := int(num(d["index"]))
			if o := blocks[i]; o != nil {
				delta := obj(d["delta"])
				switch delta["type"] {
				case "text_delta":
					o.block["text"] = str(o.block["text"]) + str(delta["text"])
				case "thinking_delta":
					o.block["thinking"] = str(o.block["thinking"]) + str(delta["thinking"])
				case "signature_delta":
					o.block["signature"] = str(o.block["signature"]) + str(delta["signature"])
				case "input_json_delta":
					o.input.WriteString(str(delta["partial_json"]))
				}
			}
			d["index"] = base + i
			out.event(typ, d)
		case "content_block_stop":
			i := int(num(d["index"]))
			if o := blocks[i]; o != nil && o.input.Len() > 0 {
				if in := decode([]byte(o.input.String())); in != nil {
					o.block["input"] = in
				}
			}
			d["index"] = base + i
			out.event(typ, d)
		case "message_delta":
			delta := obj(d["delta"])
			t.stop, t.stopSeq = delta["stop_reason"], delta["stop_sequence"]
			if u := obj(d["usage"]); u != nil {
				if n := num(u["output_tokens"]); n > 0 {
					t.out = n
				}
				if n := num(u["input_tokens"]); n > 0 {
					t.in = n
				}
			}
		case "message_stop":
			return true, nil
		case "ping":
			out.event(typ, d)
		case "error":
			out.event(typ, d)
			failure = errUpstream
			return true, nil
		}
		return false, nil
	})
	if failure != nil {
		return t, failure
	}
	if err != nil {
		return t, err
	}
	if t.message == nil {
		t.message = map[string]any{"type": "message", "role": "assistant"}
	}
	for _, i := range order {
		o := blocks[i]
		t.blocks = append(t.blocks, o.block)
		if o.ours {
			name, _ := o.block["name"].(string)
			id, _ := o.block["id"].(string)
			t.ours = append(t.ours, call{id, name, marshal(orEmpty(o.block["input"]))})
		}
	}
	return t, nil
}

// unforce lets the model stop calling tools after the first reply, so a
// tool_choice that names our tool does not ask for it forever.
func (p *Plan) unforce() {
	tc := p.payload["tool_choice"]
	switch p.format {
	case formatMessages:
		if m := obj(tc); m != nil && (m["type"] == "tool" || m["type"] == "any") {
			p.payload["tool_choice"] = map[string]any{"type": "auto"}
		}
	default:
		if tc == "required" || obj(tc) != nil {
			p.payload["tool_choice"] = "auto"
		}
	}
}

// dropTools takes the web tools away for the last reply allowed.
func (p *Plan) dropTools() {
	if p.toolsDropped {
		return
	}
	p.toolsDropped = true
	tools, _ := p.payload["tools"].([]any)
	var kept []any
	for _, t := range tools {
		m := obj(t)
		name, _ := m["name"].(string)
		if fn := obj(m["function"]); fn != nil {
			name, _ = fn["name"].(string)
		}
		if name != searchTool && name != fetchTool {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(p.payload, "tools")
		delete(p.payload, "tool_choice")
	} else {
		p.payload["tools"] = kept
		p.unforce()
	}
}
