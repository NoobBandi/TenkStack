package httpapi

import (
	"bytes"
	gocontext "context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/NoobBandi/TenkStack/internal/auth"
	"github.com/NoobBandi/TenkStack/internal/webtools"
)

// webGrant is which hosted web tools a /v1 caller may have run for it.
// Searching asks SearXNG and nothing else, so every caller may. Reading a
// page turns this machine into a fetcher of whatever URL the request
// names -- only public ones, but still -- so that stays with the keys and
// sessions of administrators, as the chat's own read_page does.
func (s *Server) webGrant(r *http.Request) webtools.Grant {
	if s.Auth == nil || !s.Auth.Enforced() {
		return webtools.Grant{Search: true, Read: true}
	}
	id := auth.Identity(r.Context())
	if id == nil {
		return webtools.Grant{}
	}
	return webtools.Grant{Search: true, Read: id.Role == "admin"}
}

// runWebTools answers a request that asked for a hosted web tool: the
// engine is asked as often as the model calls one, each time through the
// same path and with the client's own headers.
func (s *Server) runWebTools(w http.ResponseWriter, r *http.Request, path string, plan *webtools.Plan) {
	headers := r.Header.Clone()
	send := func(ctx gocontext.Context, body []byte) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.LlamaSwap.Base+"/v1/"+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for key, values := range headers {
			// The replies are read here, so they must arrive as plain text.
			if k := strings.ToLower(key); droppedHeaders[k] || k == "accept-encoding" {
				continue
			}
			for _, v := range values {
				req.Header.Add(key, v)
			}
		}
		req.Header.Set("Content-Type", "application/json")
		return upstreamClient.Do(req)
	}
	start := time.Now()
	plan.Run(r.Context(), w, s.Search, send)
	log.Printf("/v1 %s with hosted web tools (%s): %d search(es), %d page(s), %s",
		path, plan.Tools(), plan.Searches(), plan.Reads(), time.Since(start).Round(time.Millisecond))
}
