package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NoobBandi/TenkStack/internal/auth"
	"github.com/NoobBandi/TenkStack/internal/llamaswap"
	"github.com/NoobBandi/TenkStack/internal/search"
	"github.com/NoobBandi/TenkStack/internal/store/storetest"
	"github.com/NoobBandi/TenkStack/internal/users"
)

// The hosted web tools through the real /v1 route: every key may search,
// only an administrator's may read pages, and a search reaches SearXNG and
// comes back to the engine as a tool result.
func TestHostedWebTools(t *testing.T) {
	searxng := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"query": r.URL.Query().Get("q"), "results": []any{
			map[string]any{"title": "Result", "url": "https://example.org/a", "content": "the snippet"}}})
	}))
	defer searxng.Close()
	var sent []map[string]any
	var headers []http.Header
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		sent, headers = append(sent, body), append(headers, r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		if len(sent)%2 == 1 {
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"web_search","input":{"query":"q"}}],"stop_reason":"tool_use","usage":{"input_tokens":3,"output_tokens":2}}`)
			return
		}
		io.WriteString(w, `{"id":"msg_2","type":"message","role":"assistant","content":[{"type":"text","text":"answer"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`)
	}))
	defer engine.Close()

	accounts := users.New(storetest.New(t))
	admin, _ := accounts.Create("owner", "secret-1", "", "admin")
	member, _ := accounts.Create("dad", "secret-2", "", "member")
	authn := auth.New(filepath.Join(t.TempDir(), "session.key"), accounts)
	srv := &Server{Auth: authn, Users: accounts, LlamaSwap: llamaswap.NewClient(engine.URL), Search: search.New(searxng.URL)}
	h := srv.Handler()
	adminKey, _ := accounts.CreateAPIKey(admin.ID, "pi")
	memberKey, _ := accounts.CreateAPIKey(member.ID, "pi")

	post := func(key string, body string) (int, string) {
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Anthropic-Version", "2023-06-01")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	fetch := `{"max_tokens":10,"messages":[{"role":"user","content":"x"}],"tools":[{"type":"web_fetch_20250910","name":"web_fetch"}]}`
	if code, body := post(memberKey.Secret, fetch); code != 403 || !strings.Contains(body, "permission_error") {
		t.Errorf("a member's key reads pages: %d %s", code, body)
	}
	if len(sent) != 0 {
		t.Fatalf("the refused request reached the engine")
	}
	searchReq := `{"max_tokens":10,"messages":[{"role":"user","content":"x"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`
	for _, key := range []string{memberKey.Secret, adminKey.Secret} {
		code, body := post(key, searchReq)
		var msg map[string]any
		json.Unmarshal([]byte(body), &msg)
		content, _ := msg["content"].([]any)
		if code != 200 || len(content) != 3 || !bytes.Contains([]byte(body), []byte("https://example.org/a")) {
			t.Errorf("search: %d %s", code, body)
		}
	}
	if len(sent) != 4 {
		t.Fatalf("%d requests reached the engine", len(sent))
	}
	result := sent[1]["messages"].([]any)[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if !strings.Contains(result["content"].(string), "the snippet") {
		t.Errorf("the engine read the search: %v", result)
	}
	h0 := headers[0]
	if h0.Get("Authorization") != "" || h0.Get("Anthropic-Version") != "2023-06-01" {
		t.Errorf("headers to the engine: %v", h0)
	}
}
