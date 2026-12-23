package handlers

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/limit"
	"github.com/Zerout/logpasta/store/test_sqlite"
)

// maxLogEntry is generous, because escaping can make text four times as long.
const maxLogEntry = 20 * 1024

func newTestServer(t *testing.T, maxCharLimit int64) defaultServer {
	t.Helper()
	s := defaultServer{
		router:        http.NewServeMux(),
		store:         test_sqlite.New(),
		ipRateLimiter: limit.New(0),
		uploadFolder:  t.TempDir(),
		maxCharLimit:  maxCharLimit,
	}
	s.routes()
	return s
}

func TestLongRequestsMakeShortLogEntries(t *testing.T) {
	s := newTestServer(t, MaxPasteCharacters)
	long := strings.Repeat("%01\x01", 20_000)

	for _, tt := range []struct {
		description string
		method      string
		uri         string
	}{
		{description: "long address", method: http.MethodGet, uri: "/" + long},
		{description: "long query", method: http.MethodGet, uri: "/?" + long},
		{description: "long method", method: strings.Repeat("A", 60_000), uri: "/"},
	} {
		t.Run(tt.description, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Method = tt.method
			req.RequestURI = tt.uri
			var out bytes.Buffer

			AccessLogHandler(&out, s.router).ServeHTTP(httptest.NewRecorder(), req)

			if got := out.Len(); got > maxLogEntry {
				t.Errorf("the log entry has %d bytes, want at most %d", got, maxLogEntry)
			}
			if got := out.String(); !strings.Contains(got, `... `) || !strings.Contains(got, ` HTTP/1.1" `) {
				t.Errorf("the log entry isn't shortened as expected: %.80s", got)
			}
		})
	}
}

func TestMalformedFormsMakeShortLogEntries(t *testing.T) {
	s := newTestServer(t, MaxPasteCharacters)
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	body := "--b\r\n" + strings.Repeat("\x1b", 15_000) + "\r\n\r\ntext\r\n--b--\r\n"
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	w := httptest.NewRecorder()

	s.router.ServeHTTP(w, req)

	if got, want := w.Code, http.StatusBadRequest; got != want {
		t.Errorf("status=%d, want=%d", got, want)
	}
	if got := out.Len(); got == 0 || got > maxLogEntry {
		t.Errorf("the log entry has %d bytes, want between 1 and %d", got, maxLogEntry)
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Error("the log entry contains control characters from the client")
	}
}

// countingReader counts how much of a request the server reads.
type countingReader struct {
	io.Reader
	bytes int
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytes += n
	return n, err
}

func TestLongPartHeadersAreRejectedEarly(t *testing.T) {
	const megabyte = 1024 * 1024
	header := "Content-Disposition: form-data; name=\"_\"\r\nX-Long: "
	for _, tt := range []struct {
		description string
		body        string
		wantAtMost  int
	}{
		{
			description: "first part",
			body:        "--b\r\n" + header + strings.Repeat("x", megabyte),
			wantAtMost:  32 * 1024,
		},
		{
			description: "second part, after a large one",
			body: "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a\"\r\n\r\n" +
				strings.Repeat("y", 200*1024) + "\r\n--b\r\n" + header + strings.Repeat("x", megabyte),
			wantAtMost: (200 + 32) * 1024,
		},
		{
			description: "text before the first part",
			body:        strings.Repeat("x\r\n", megabyte/3),
			wantAtMost:  32 * 1024,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			s := newTestServer(t, 2*megabyte)
			body := &countingReader{Reader: strings.NewReader(tt.body)}
			req := httptest.NewRequest(http.MethodPost, "/", body)
			req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
			w := httptest.NewRecorder()

			s.router.ServeHTTP(w, req)

			if got, want := w.Code, http.StatusBadRequest; got != want {
				t.Errorf("status=%d, want=%d", got, want)
			}
			if body.bytes > tt.wantAtMost {
				t.Errorf("read %d bytes, want at most %d", body.bytes, tt.wantAtMost)
			}
			expectEmptyFolder(t, s.uploadFolder)
		})
	}
}

func TestLargePartsBeforeThePasteAreSkipped(t *testing.T) {
	s := newTestServer(t, 1024*1024)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	large := strings.Repeat("z", 5*maxPartHeader)
	for i := range 3 {
		file, err := form.CreateFormFile("file", fmt.Sprintf("%s-%d.log", strings.Repeat("n", 200), i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, large); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.WriteField("_", "the paste"); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("other", large); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()

	s.router.ServeHTTP(w, req)

	if got, want := w.Code, http.StatusOK; got != want {
		t.Fatalf("status=%d, want=%d: %s", got, want, w.Body.String())
	}
	link := strings.TrimSpace(w.Body.String())
	if got, want := storedContents(t, s.store, link[strings.LastIndex(link, "/")+1:]), "the paste"; got != want {
		t.Errorf("stored %.40q, want=%q", got, want)
	}
}

func TestPastesThatAreTooLargeGetAClearMessage(t *testing.T) {
	const maxSize = 100_000
	for _, size := range []int{maxSize + 1, maxSize + 5_000, 5 * maxSize} {
		contents := strings.Repeat("a", size)
		form, contentType := encodeForm(t, []formPart{{name: "_", contents: contents}})
		for _, tt := range []struct {
			method, contentType string
			body                io.Reader
		}{
			{method: http.MethodPut, contentType: "text/plain", body: strings.NewReader(contents)},
			{method: http.MethodPost, contentType: contentType, body: form},
		} {
			t.Run(fmt.Sprintf("%s %d", tt.method, size), func(t *testing.T) {
				s := newTestServer(t, maxSize)
				req := httptest.NewRequest(tt.method, "/", tt.body)
				req.Header.Set("Content-Type", tt.contentType)
				w := httptest.NewRecorder()

				s.router.ServeHTTP(w, req)

				if got, want := w.Code, http.StatusBadRequest; got != want {
					t.Errorf("status=%d, want=%d", got, want)
				}
				if got, want := strings.TrimSpace(w.Body.String()), "body too long"; got != want {
					t.Errorf("message=%q, want=%q", got, want)
				}
			})
		}
	}
}
