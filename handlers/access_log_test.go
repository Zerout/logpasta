package handlers

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/store/test_sqlite"
)

func TestAccessLog(t *testing.T) {
	ds := test_sqlite.New()
	for _, id := range []string{"12345678", "abcdefghij"} {
		if err := ds.InsertEntry(id, "dummy entry"); err != nil {
			t.Fatal(err)
		}
	}
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        ds,
		maxCharLimit: MaxPasteCharacters,
	}
	s.routes()

	for _, tt := range []struct {
		description string
		method      string
		uri         string
		user        *url.Userinfo
		want        string
	}{
		{
			description: "homepage",
			method:      http.MethodGet,
			uri:         "/",
			want:        `"GET / HTTP/1.1" 200 `,
		},
		{
			description: "static file",
			method:      http.MethodGet,
			uri:         "/static/css/style.css?v=1",
			want:        `"GET /static/css/style.css?v=1 HTTP/1.1" 200 `,
		},
		{
			description: "paste",
			method:      http.MethodGet,
			uri:         "/abcdefghij",
			want:        `"GET /ab*** HTTP/1.1" 200 `,
		},
		{
			description: "paste with a short ID from an earlier version",
			method:      http.MethodGet,
			uri:         "/12345678",
			want:        `"GET /12*** HTTP/1.1" 200 `,
		},
		{
			description: "paste with an escaped ID and a query",
			method:      http.MethodHead,
			uri:         "/%61bcdefghij?abcdefghij",
			want:        `"HEAD /ab*** HTTP/1.1" 200 `,
		},
		{
			description: "missing paste",
			method:      http.MethodGet,
			uri:         "/ABCDEFGHIJ",
			want:        `"GET /AB*** HTTP/1.1" 404 `,
		},
		{
			description: "paste link with a period that someone copied along",
			method:      http.MethodGet,
			uri:         "/abcdefghij.",
			want:        `"GET /ab***. HTTP/1.1" 404 `,
		},
		{
			description: "paste link with more path segments",
			method:      http.MethodGet,
			uri:         "/12345678/extra",
			want:        `"GET /12***/extra HTTP/1.1" 404 `,
		},
		{
			description: "paste link with the wrong method",
			method:      http.MethodPost,
			uri:         "/abcdefghij",
			want:        `"POST /ab*** HTTP/1.1" 405 `,
		},
		{
			description: "path that can't be a paste link",
			method:      http.MethodGet,
			uri:         "/wp-login.php?user=admin",
			want:        `"GET /wp-login.php?user=admin HTTP/1.1" 404 `,
		},
		{
			description: "username with a line break",
			method:      http.MethodGet,
			uri:         "/",
			user:        url.User("bob\n127.0.0.1 - - fake line"),
			want:        `"GET / HTTP/1.1" 200 `,
		},
		{
			description: "paste link with a line break",
			method:      http.MethodGet,
			uri:         "/12345678%0Afake%1B",
			want:        `"GET /12***\nfake\x1b HTTP/1.1" 404 `,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			var out bytes.Buffer
			req := httptest.NewRequest(tt.method, tt.uri, nil)
			req.URL.User = tt.user
			AccessLogHandler(&out, s.Router()).ServeHTTP(httptest.NewRecorder(), req)

			got := out.String()
			if strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
				t.Fatalf("want exactly one line, got %q", got)
			}
			if !strings.HasPrefix(got, "192.0.2.1 - - [") {
				t.Errorf("log line %q does not start with the client IP and no username", got)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("log line %q does not contain %q", got, tt.want)
			}
		})
	}
}

// The log recognizes links by the length of their ID, so this test fails if new
// IDs get a length that the log doesn't know.
func TestAccessLogRecognizesNewLinks(t *testing.T) {
	id := generateEntryId()
	var out bytes.Buffer
	req := httptest.NewRequest(http.MethodGet, "/"+id, nil)
	AccessLogHandler(&out, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req)

	if got := out.String(); strings.Contains(got, id) || !strings.Contains(got, "***") {
		t.Errorf("log line %q contains the complete link to the new paste %s", got, id)
	}
}

func TestStorageErrorsDoNotLogPasteLinks(t *testing.T) {
	var out bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(previous)

	s := defaultServer{
		store:  getErrorStore{err: errors.New("database unavailable")},
		router: http.NewServeMux(),
	}
	s.routes()
	req := httptest.NewRequest(http.MethodGet, "/abcdefghij", nil)
	AccessLogHandler(&out, s.Router()).ServeHTTP(httptest.NewRecorder(), req)

	if got := out.String(); !strings.Contains(got, "database unavailable") || strings.Contains(got, "abcd") {
		t.Errorf("want the error without the paste's ID, got %q", got)
	}
}
