package handlers

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/store/test_sqlite"
)

func TestResponsesSetSecurityHeaders(t *testing.T) {
	t.Chdir("..")
	ds := test_sqlite.New()
	if err := ds.InsertEntry("12345678", "<script>alert(1)</script>"); err != nil {
		t.Fatal(err)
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
		path        string
	}{
		{description: "homepage", method: http.MethodGet, path: "/"},
		{description: "paste", method: http.MethodGet, path: "/12345678"},
		{description: "missing paste", method: http.MethodGet, path: "/missing1"},
		{description: "stylesheet", method: http.MethodGet, path: "/static/css/style.css"},
		{description: "script", method: http.MethodGet, path: "/static/js/app.js"},
		{description: "favicon", method: http.MethodGet, path: "/favicon.ico"},
		{description: "unknown path", method: http.MethodGet, path: "/unknown/extra"},
		{description: "rejected upload", method: http.MethodPut, path: "/"},
	} {
		t.Run(tt.description, func(t *testing.T) {
			w := httptest.NewRecorder()
			s.Router().ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
			if got, want := w.Header().Get("X-Content-Type-Options"), "nosniff"; got != want {
				t.Errorf("X-Content-Type-Options=%q, want=%q", got, want)
			}
			if got, want := w.Header().Get("Referrer-Policy"), "no-referrer"; got != want {
				t.Errorf("Referrer-Policy=%q, want=%q", got, want)
			}
			if got, want := w.Header().Get("X-Frame-Options"), "DENY"; got != want {
				t.Errorf("X-Frame-Options=%q, want=%q", got, want)
			}
		})
	}
}

func TestPastesCannotRunAsActiveContent(t *testing.T) {
	ds := test_sqlite.New()
	const contents = "<script>alert(document.cookie)</script>"
	if err := ds.InsertEntry("12345678", contents); err != nil {
		t.Fatal(err)
	}
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        ds,
		maxCharLimit: MaxPasteCharacters,
	}
	s.routes()

	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/12345678", nil))

	if got, want := w.Code, http.StatusOK; got != want {
		t.Fatalf("status=%d, want=%d", got, want)
	}
	if got, want := w.Header().Get("Content-Type"), "text/plain; charset=UTF-8"; got != want {
		t.Errorf("Content-Type=%q, want=%q", got, want)
	}
	if got, want := w.Header().Get("Content-Security-Policy"), "default-src 'none'; sandbox"; got != want {
		t.Errorf("Content-Security-Policy=%q, want=%q", got, want)
	}
	if got, want := w.Body.String(), contents; got != want {
		t.Errorf("body=%q, want=%q (pastes must be served unmodified)", got, want)
	}
}

func TestPastesStayOutOfCachesAndSearchEngines(t *testing.T) {
	ds := test_sqlite.New()
	if err := ds.InsertEntry("12345678", "dummy entry"); err != nil {
		t.Fatal(err)
	}
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        ds,
		maxCharLimit: MaxPasteCharacters,
	}
	s.routes()

	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/12345678", nil))

	if got, want := w.Code, http.StatusOK; got != want {
		t.Fatalf("status=%d, want=%d", got, want)
	}
	if got, want := w.Header().Get("Cache-Control"), "no-store"; got != want {
		t.Errorf("Cache-Control=%q, want=%q", got, want)
	}
	if got, want := w.Header().Get("X-Robots-Tag"), "noindex, nofollow"; got != want {
		t.Errorf("X-Robots-Tag=%q, want=%q", got, want)
	}
}

func TestEntryIdsAreShortButHardToGuess(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := generateEntryId()
		if got, want := len(id), 10; got != want {
			t.Fatalf("ID %q has %d characters, want %d", id, got, want)
		}
		if seen[id] {
			t.Fatalf("ID %q was generated twice", id)
		}
		seen[id] = true
	}
}

func openFileDescriptors(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("can't count open files on this platform: %v", err)
	}
	return len(entries)
}

func TestMultipartUploadsDoNotLeakFiles(t *testing.T) {
	// With a small limit, uploaded file parts spill from memory to temporary
	// files on disk, which the handler must close.
	const maxCharLimit = 1000
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        test_sqlite.New(),
		maxCharLimit: maxCharLimit,
	}
	s.routes()

	before := openFileDescriptors(t)
	const uploads = 50
	for i := 0; i < uploads; i++ {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("_", "log.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(strings.Repeat("A", maxCharLimit+100))); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, "/", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, req)
		if got, want := w.Code, http.StatusBadRequest; got != want {
			t.Fatalf("status=%d, want=%d (paste is over the limit)", got, want)
		}
		if req.MultipartForm != nil {
			if err := req.MultipartForm.RemoveAll(); err != nil {
				t.Fatal(err)
			}
		}
	}

	if leaked := openFileDescriptors(t) - before; leaked > uploads/10 {
		t.Fatalf("%d file descriptors leaked after %d uploads", leaked, uploads)
	}
}
