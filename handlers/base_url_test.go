package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/limit"
	"github.com/Zerout/logpasta/store/test_sqlite"
)

func TestLinksToNewPastes(t *testing.T) {
	for _, tt := range []struct {
		description string
		baseURL     string
		behindProxy string
		host        string
		wantPrefix  string
	}{
		{
			description: "no address configured",
			host:        "paste.example.com",
			wantPrefix:  "http://paste.example.com/",
		},
		{
			description: "no address configured, behind a proxy",
			behindProxy: "y",
			host:        "paste.example.com",
			wantPrefix:  "https://paste.example.com/",
		},
		{
			description: "client asks for another host",
			baseURL:     "https://paste.example.com",
			host:        "other.example",
			wantPrefix:  "https://paste.example.com/",
		},
		{
			description: "proxy passes on an internal address",
			baseURL:     "https://paste.example.com:8443",
			behindProxy: "y",
			host:        "127.0.0.1:3001",
			wantPrefix:  "https://paste.example.com:8443/",
		},
		{
			description: "configured address without TLS, behind a proxy",
			baseURL:     "http://paste.example.com",
			behindProxy: "y",
			host:        "paste.example.com",
			wantPrefix:  "http://paste.example.com/",
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			t.Setenv("LP_BEHIND_PROXY", tt.behindProxy)
			s := defaultServer{
				router:        http.NewServeMux(),
				store:         test_sqlite.New(),
				siteProps:     SiteProperties{BaseURL: tt.baseURL},
				ipRateLimiter: limit.New(0),
				maxCharLimit:  MaxPasteCharacters,
				uploadFolder:  t.TempDir(),
			}
			s.routes()
			body, contentType := encodeForm(t, []formPart{{name: "_", contents: "dummy entry"}})
			req := httptest.NewRequest(http.MethodPost, "/", body)
			req.Host = tt.host
			req.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()

			s.Router().ServeHTTP(w, req)

			if got, want := w.Code, http.StatusOK; got != want {
				t.Fatalf("status=%d, want=%d", got, want)
			}
			id, ok := strings.CutPrefix(strings.TrimSpace(w.Body.String()), tt.wantPrefix)
			if !ok {
				t.Fatalf("link=%q, want it to start with %q", w.Body.String(), tt.wantPrefix)
			}
			if got, want := storedContents(t, s.store, id), "dummy entry"; got != want {
				t.Errorf("stored=%q, want=%q", got, want)
			}
		})
	}
}
