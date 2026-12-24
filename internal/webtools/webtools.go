// Package webtools runs the hosted web tools of the model APIs -- Claude's
// web_search and web_fetch, OpenAI's web_search -- on this machine, so a
// client that asks the API for them gets them from any local model.
//
// The engines know only function tools. A request that asks for a hosted
// tool has it swapped for a function of the same purpose; when the model
// calls it, the proxy searches SearXNG or reads the page, puts the result
// into the conversation and asks the engine again, until the model answers
// without calling one. The client sees what the hosted tool would have
// shown it: the searches and their results in its own API's shape, and one
// reply, streamed if it asked for a stream.
package webtools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NoobBandi/TenkStack/internal/api"
)

// Grant is what the caller may have run for it.
type Grant struct {
	Search bool
	Read   bool
}

// Backend searches and reads pages; *search.Client is one.
type Backend interface {
	Search(ctx context.Context, query string, limit int) (api.SearchResponse, error)
	Read(ctx context.Context, pageURL, query string) (map[string]any, error)
}

// Upstream sends a request body to the engine at the path the client asked
// for, and returns its response.
type Upstream func(ctx context.Context, body []byte) (*http.Response, error)

// Refusal is a request the proxy answers itself, in the client's API's
// error shape.
type Refusal struct {
	Status  int
	Message string
	format  format
}

func (r *Refusal) Error() string { return r.Message }

// Write sends the refusal.
func (r *Refusal) Write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.Status)
	json.NewEncoder(w).Encode(errorBody(r.format, r.Status, r.Message))
}

type format int

const (
	formatChat format = iota
	formatMessages
	formatResponses
)

// maxTurns bounds the requests one call may make of the engine. The last
// one is made without the web tools, so the model has to answer.
const maxTurns = 10

const (
	searchTool = "web_search"
	fetchTool  = "web_fetch"
)

type filter struct{ allowed, blocked []string }

// Plan is one request that asks for the web tools, rewritten for the
// engine, and what it may still do.
type Plan struct {
	format       format
	payload      map[string]any
	stream       bool
	search, read bool
	maxSearch    int // 0 is no limit
	maxRead      int
	searchFilter filter
	readFilter   filter
	limit        int // results per search
	readChars    int // 0 is the reader's own limit
	usageAsked   bool

	searches, reads int
	backend         Backend
	send            Upstream
	toolsDropped    bool
}

// Searches and Reads are how many of each the request ran.
func (p *Plan) Searches() int { return p.searches }
func (p *Plan) Reads() int    { return p.reads }

// Tools names what the plan offers the model, for the log.
func (p *Plan) Tools() string {
	switch {
	case p.search && p.read:
		return "search+fetch"
	case p.read:
		return "fetch"
	}
	return "search"
}

// Prepare returns the plan for a request that asks for a hosted web tool,
// nil for one that does not, and a *Refusal for one that asks for a tool
// the caller may not have.
func Prepare(path string, body []byte, grant Grant) (*Plan, error) {
	// Every request passes through here, some with images inline; one that
	// names no web tool is not decoded again.
	if !bytes.Contains(body, []byte(searchTool)) && !bytes.Contains(body, []byte(fetchTool)) {
		return nil, nil
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil || payload == nil {
		return nil, nil
	}
	var p *Plan
	var err error
	switch path {
	case "chat/completions":
		p, err = prepareChat(payload, grant)
	case "messages":
		p, err = prepareMessages(payload, grant)
	case "responses":
		p, err = prepareResponses(payload, grant)
	}
	if p == nil || err != nil {
		return nil, err
	}
	p.stream, _ = payload["stream"].(bool)
	return p, nil
}

// Run answers the request, writing the client's response to w.
func (p *Plan) Run(ctx context.Context, w http.ResponseWriter, backend Backend, send Upstream) {
	p.backend, p.send = backend, send
	switch p.format {
	case formatMessages:
		p.runMessages(ctx, w)
	case formatResponses:
		p.runResponses(ctx, w)
	default:
		p.runChat(ctx, w)
	}
}

// refuse checks what the request asks for against what the caller may
// have, and that no tool of the client's has one of the names the engine
// will be given.
func (p *Plan) refuse(grant Grant, names []string) error {
	if p.search && !grant.Search {
		return &Refusal{http.StatusForbidden, "web search is not available to this caller", p.format}
	}
	if p.read && !grant.Read {
		return &Refusal{http.StatusForbidden, "web_fetch reads pages for an administrator's key only; web_search is open to every key", p.format}
	}
	for _, n := range names {
		if n == searchTool || n == fetchTool {
			return &Refusal{http.StatusBadRequest, fmt.Sprintf("a tool of the request is named %s, which the hosted web tool uses", n), p.format}
		}
	}
	return nil
}

type spec struct {
	name, description string
	params            map[string]any
}

func (p *Plan) specs() []spec {
	var out []spec
	if p.search {
		d := []string{
			"Search the web and get back titles, URLs and snippets.",
			"Use it for anything recent, anything version-specific, and anything you would otherwise be recalling rather than knowing.",
		}
		if p.read {
			d = append(d, "The snippets are often enough on their own; open a page with web_fetch only when they are not.")
		}
		// Without the date a model reads results dated after its training
		// as suspect, and spends its reply doubting them.
		d = append(d, "Cite the pages you rely on as markdown links.", "Today's date is "+time.Now().Format("2006-01-02")+".")
		out = append(out, spec{searchTool, strings.Join(d, "\n"), map[string]any{
			"type":       "object",
			"properties": map[string]any{"query": map[string]any{"type": "string", "description": "What to search for."}},
			"required":   []any{"query"},
		}})
	}
	if p.read {
		out = append(out, spec{fetchTool, strings.Join([]string{
			"Fetch one web page (http or https) and return its visible text.",
			"Give `query` whenever you know what you are after: only the passages that match it come back, with the opening.",
			"Matching is on words, not meaning, so use the words the page itself would use.",
			"Omit it to read from the top.",
		}, "\n"), map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":   map[string]any{"type": "string", "description": "An http or https URL."},
				"query": map[string]any{"type": "string", "description": "Words to pick the passages by."},
			},
			"required": []any{"url"},
		}})
	}
	return out
}

// hosted says which hosted tool a tool entry's type asks for: the APIs' own
// names (web_search_20250305, web_search, web_fetch_20250910, ...) or
// TenkStack's ts_web_search and ts_web_fetch, which every format takes, with
// or without a version after them.
func hosted(typ string) string {
	switch {
	case strings.HasPrefix(typ, "ts_web_search"), strings.HasPrefix(typ, "web_search"):
		return searchTool
	case strings.HasPrefix(typ, "ts_web_fetch"), strings.HasPrefix(typ, "web_fetch_"):
		return fetchTool
	}
	return ""
}

// impliesFetch is OpenAI's own web_search, which opens pages as well as
// searching; TenkStack's names say exactly which tool they mean.
func impliesFetch(typ string) bool {
	return strings.HasPrefix(typ, "web_search")
}

func (p *Plan) isOurs(name string) bool {
	return (name == searchTool && p.search) || (name == fetchTool && p.read)
}

type call struct{ id, name, args string }

// outcome is one tool call run: what the model reads, and what the client
// is shown of it.
type outcome struct {
	call  call
	query string
	url   string
	hits  []api.SearchHit
	page  map[string]any
	code  string // the client API's error code; "" when it worked
	text  string
}

func (p *Plan) exec(ctx context.Context, c call) outcome {
	o := outcome{call: c}
	args := map[string]any{}
	if strings.TrimSpace(c.args) != "" {
		if err := json.Unmarshal([]byte(c.args), &args); err != nil {
			o.code, o.text = "invalid_tool_input", "The arguments were not valid JSON: "+err.Error()
			return o
		}
	}
	switch c.name {
	case searchTool:
		o.query, _ = args["query"].(string)
		o.query = strings.TrimSpace(o.query)
		switch {
		case o.query == "":
			o.code, o.text = "invalid_tool_input", "web_search needs a query."
			return o
		case p.maxSearch > 0 && p.searches >= p.maxSearch:
			o.code, o.text = "max_uses_exceeded", "No more searches are allowed in this request. Answer with what you have."
			return o
		}
		p.searches++
		q, limit := o.query, p.limit
		if len(p.searchFilter.allowed) == 1 {
			q += " site:" + p.searchFilter.allowed[0]
		}
		if len(p.searchFilter.allowed)+len(p.searchFilter.blocked) > 0 {
			limit *= 3 // some will be filtered out
		}
		found, err := p.backend.Search(ctx, q, limit)
		if err != nil {
			o.code, o.text = "unavailable", "The search failed: "+err.Error()
			return o
		}
		for _, h := range found.Results {
			if len(o.hits) < p.limit && p.searchFilter.admits(hitURL(h)) {
				o.hits = append(o.hits, h)
			}
		}
		o.text = describeSearch(o.query, o.hits, found.Answers)
	case fetchTool:
		o.url, _ = args["url"].(string)
		o.url = strings.TrimSpace(o.url)
		query, _ := args["query"].(string)
		u, err := url.Parse(o.url)
		switch {
		case o.url == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			o.code, o.text = "invalid_tool_input", "web_fetch needs an http or https URL."
			return o
		case !p.readFilter.admits(o.url):
			o.code, o.text = "url_not_allowed", o.url+" is outside the domains this request allows."
			return o
		case p.maxRead > 0 && p.reads >= p.maxRead:
			o.code, o.text = "max_uses_exceeded", "No more pages may be read in this request. Answer with what you have."
			return o
		}
		p.reads++
		page, err := p.backend.Read(ctx, o.url, query)
		if err != nil {
			o.code, o.text = "url_not_accessible", "Could not read "+o.url+": "+err.Error()
			return o
		}
		if text, _ := page["text"].(string); p.readChars > 0 && len([]rune(text)) > p.readChars {
			page["text"], page["truncated"] = string([]rune(text)[:p.readChars]), true
		}
		o.page = page
		o.text = describePage(page)
	default:
		o.code, o.text = "unavailable", "There is no tool named "+c.name+"."
	}
	return o
}

func hitURL(h api.SearchHit) string {
	if s, ok := h.URL.(string); ok {
		return s
	}
	return fmt.Sprint(h.URL)
}

func describeSearch(query string, hits []api.SearchHit, answers []any) string {
	var parts []string
	if len(answers) > 0 {
		lines := make([]string, len(answers))
		for i, a := range answers {
			lines[i] = fmt.Sprint(a)
		}
		parts = append(parts, "Direct answer:\n"+strings.Join(lines, "\n"))
	}
	if len(hits) == 0 {
		return strings.Join(append(parts, fmt.Sprintf("No results for %q. Try other words.", query)), "\n\n")
	}
	list := make([]string, len(hits))
	for i, h := range hits {
		lines := []string{fmt.Sprintf("[%d] %s", i+1, h.Title), "    " + hitURL(h)}
		if s, ok := h.Published.(string); ok && len(s) >= 10 {
			lines = append(lines, "    "+s[:10])
		}
		if h.Snippet != "" {
			lines = append(lines, "    "+h.Snippet)
		}
		list[i] = strings.Join(lines, "\n")
	}
	return strings.Join(append(parts, strings.Join(list, "\n\n")), "\n\n")
}

func describePage(page map[string]any) string {
	str := func(k string) string { s, _ := page[k].(string); return s }
	if note := str("note"); note != "" {
		return str("url") + "\n\n" + note
	}
	if strings.TrimSpace(str("text")) == "" {
		return str("url") + "\n\nThe page has no readable text; it may build its content with JavaScript."
	}
	head := str("url")
	if t := str("title"); t != "" {
		head = t + "\n" + head
	}
	parts := []string{head, str("text")}
	query, matched, truncated := str("query"), page["matched"] == true, page["truncated"] == true
	switch {
	case query != "" && matched:
		parts = append(parts, fmt.Sprintf("(The page has about %v characters; above are the %v of %v passages that best match %q, with skipped parts marked […]. Read again with other words for other parts.)",
			page["chars_total"], page["passages_used"], page["passages_total"], query))
	case query != "" && str("reason") == "everywhere":
		parts = append(parts, fmt.Sprintf("(%q is in every passage of the page, so nothing stood out; above is the opening. Use a narrower word.)", query))
	case query != "":
		parts = append(parts, fmt.Sprintf("(The page does not contain %q; above is the opening. Try the words the page itself would use.)", query))
	case truncated:
		parts = append(parts, "(The page is long; above is the opening. Give query to get the passages that match it.)")
	}
	return strings.Join(parts, "\n\n")
}

// admits says whether a URL passes the request's domain lists. An entry
// matches its domain and the domain's subdomains, and may carry a path.
func (f filter) admits(raw string) bool {
	if len(f.allowed)+len(f.blocked) == 0 {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	for _, d := range f.blocked {
		if domainMatch(u, d) {
			return false
		}
	}
	if len(f.allowed) == 0 {
		return true
	}
	for _, d := range f.allowed {
		if domainMatch(u, d) {
			return true
		}
	}
	return false
}

func domainMatch(u *url.URL, entry string) bool {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	domain, path, _ := strings.Cut(entry, "/")
	if host != domain && !strings.HasSuffix(host, "."+domain) {
		return false
	}
	return path == "" || strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), path)
}

func domains(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, item := range list {
		s, _ := item.(string)
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
		s = strings.TrimSuffix(strings.TrimPrefix(s, "www."), "/")
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// contextLimit is OpenAI's search_context_size as a number of results.
func contextLimit(size any) int {
	switch size {
	case "low":
		return 4
	case "high":
		return 8
	}
	return 6
}

func num(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func decode(b []byte) any {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

func marshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func writeBody(w io.Writer, v any) { json.NewEncoder(w).Encode(v) }

// errUpstream is an error the engine reported inside its stream, which has
// been passed on to the client as it was.
var errUpstream = errors.New("the engine reported an error")

func encodeSnippet(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func decodeSnippet(s string) string {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// ---- the engine's side ----------------------------------------------------

// post sends the current payload. A response that is not a success is
// returned with ok false; the caller relays it or reports it.
func (p *Plan) post(ctx context.Context) (*http.Response, error) {
	body, err := json.Marshal(p.payload)
	if err != nil {
		return nil, err
	}
	return p.send(ctx, body)
}

// relay passes an engine's refusal through unchanged.
func relay(w http.ResponseWriter, resp *http.Response) {
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func errorBody(f format, status int, message string) any {
	switch f {
	case formatMessages:
		kind := "api_error"
		switch status {
		case http.StatusBadRequest:
			kind = "invalid_request_error"
		case http.StatusForbidden:
			kind = "permission_error"
		}
		return map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": message}}
	default:
		kind := "server_error"
		if status < 500 {
			kind = "invalid_request_error"
		}
		return map[string]any{"error": map[string]any{"message": message, "type": kind, "param": nil, "code": nil}}
	}
}

type event struct {
	name string
	data []byte
}

// readEvents calls fn for each server-sent event until fn says stop or the
// stream ends.
func readEvents(r io.Reader, fn func(event) (bool, error)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var name string
	var data []byte
	has := false
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			switch {
			case len(line) == 0:
				if has {
					if stop, ferr := fn(event{name, data}); ferr != nil || stop {
						return ferr
					}
				}
				name, data, has = "", nil, false
			case line[0] == ':':
			case bytes.HasPrefix(line, []byte("event:")):
				name = strings.TrimSpace(string(line[len("event:"):]))
			case bytes.HasPrefix(line, []byte("data:")):
				d := bytes.TrimPrefix(line[len("data:"):], []byte(" "))
				if has {
					data = append(data, '\n')
				}
				data, has = append(data, d...), true
			}
		}
		if err != nil {
			if has {
				if _, ferr := fn(event{name, data}); ferr != nil {
					return ferr
				}
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// sink is the client's event stream, begun on the first write.
type sink struct {
	w       http.ResponseWriter
	f       http.Flusher
	started bool
}

func newSink(w http.ResponseWriter) *sink {
	f, _ := w.(http.Flusher)
	return &sink{w: w, f: f}
}

func (s *sink) begin() {
	if s.started {
		return
	}
	s.started = true
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	s.w.WriteHeader(http.StatusOK)
}

func (s *sink) write(b []byte) {
	s.begin()
	s.w.Write(b)
	if s.f != nil {
		s.f.Flush()
	}
}

// event writes a named event, as Anthropic's and the Responses API's
// streams carry.
func (s *sink) event(name string, v any) {
	b, _ := json.Marshal(v)
	s.write([]byte("event: " + name + "\ndata: " + string(b) + "\n\n"))
}

// data writes an unnamed one, as Chat Completions' stream does.
func (s *sink) data(v any) {
	b, _ := json.Marshal(v)
	s.write([]byte("data: " + string(b) + "\n\n"))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(v)
}

// isStream says whether a response is the event stream asked for.
func isStream(resp *http.Response) bool {
	return strings.Contains(resp.Header.Get("Content-Type"), "event-stream")
}

func decodeJSON(resp *http.Response) (map[string]any, error) {
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the engine's reply is not JSON: %w", err)
	}
	return out, nil
}
