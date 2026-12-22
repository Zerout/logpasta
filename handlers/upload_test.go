package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zerout/logpasta/store"
	"github.com/Zerout/logpasta/store/sqlite"
	"github.com/Zerout/logpasta/store/test_sqlite"
)

func TestUploadKeepsOnlySmallPastesInMemory(t *testing.T) {
	for _, tt := range []struct {
		size         int
		fileExpected bool
	}{
		{size: 0, fileExpected: false},
		{size: maxUploadMemory, fileExpected: false},
		{size: maxUploadMemory + 1, fileExpected: true},
		{size: 5 * maxUploadMemory, fileExpected: true},
	} {
		t.Run(strconv.Itoa(tt.size), func(t *testing.T) {
			before := openFileDescriptors(t)
			folder := t.TempDir()
			contents := strings.Repeat("0123456789abcde\n", tt.size/16+1)[:tt.size]

			u := &upload{folder: folder}
			if _, err := io.Copy(u, strings.NewReader(contents)); err != nil {
				t.Fatal(err)
			}

			if got, want := u.file != nil, tt.fileExpected; got != want {
				t.Errorf("uses a file=%v, want=%v", got, want)
			}
			if got := u.memory.Len(); got > maxUploadMemory {
				t.Errorf("%d bytes are in memory, want at most %d", got, maxUploadMemory)
			}
			if got, want := u.size, int64(tt.size); got != want {
				t.Errorf("size=%d, want=%d", got, want)
			}
			files, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) > 0 {
				t.Errorf("found %s, but a crash must not leave files behind", files[0].Name())
			}
			got, err := u.contents()
			if err != nil {
				t.Fatal(err)
			}
			if got != contents {
				t.Error("contents differ from what was uploaded")
			}

			u.close()
			if leaked := openFileDescriptors(t) - before; leaked > 0 {
				t.Errorf("%d file descriptors leaked", leaked)
			}
		})
	}
}

type formPart struct {
	name     string
	filename string
	contents string
}

func encodeForm(t *testing.T, parts []formPart) (body *bytes.Buffer, contentType string) {
	t.Helper()
	body = &bytes.Buffer{}
	w := multipart.NewWriter(body)
	for _, p := range parts {
		var part io.Writer
		var err error
		if p.filename != "" {
			part, err = w.CreateFormFile(p.name, p.filename)
		} else {
			part, err = w.CreateFormField(p.name)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, p.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return body, w.FormDataContentType()
}

func TestFormUploads(t *testing.T) {
	large := strings.Repeat("large file\n", 20000)
	for _, tt := range []struct {
		description string
		parts       []formPart
		statusWant  int
		contents    string
	}{
		{
			description: "value",
			parts:       []formPart{{name: "_", contents: "value"}},
			statusWant:  http.StatusOK,
			contents:    "value",
		},
		{
			description: "large file",
			parts:       []formPart{{name: "_", filename: "a.log", contents: large}},
			statusWant:  http.StatusOK,
			contents:    large,
		},
		{
			description: "value after a large file",
			parts: []formPart{
				{name: "file", filename: "a.log", contents: large},
				{name: "text", contents: "value"},
			},
			statusWant: http.StatusOK,
			contents:   "value",
		},
		{
			description: "value before a file",
			parts: []formPart{
				{name: "text", contents: "value"},
				{name: "file", filename: "a.log", contents: large},
			},
			statusWant: http.StatusOK,
			contents:   "value",
		},
		{
			description: "first of several files",
			parts: []formPart{
				{name: "a", filename: "a.log", contents: "first"},
				{name: "b", filename: "b.log", contents: "second"},
			},
			statusWant: http.StatusOK,
			contents:   "first",
		},
		{
			description: "part without a name",
			parts: []formPart{
				{name: "", contents: "ignored"},
				{name: "_", contents: "value"},
			},
			statusWant: http.StatusOK,
			contents:   "value",
		},
		{
			description: "no parts",
			statusWant:  http.StatusBadRequest,
		},
		{
			description: "too many parts",
			parts:       append([]formPart{{name: "_", contents: "value"}}, make([]formPart, maxFormParts)...),
			statusWant:  http.StatusBadRequest,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			ds := test_sqlite.New()
			s := defaultServer{
				router:       http.NewServeMux(),
				store:        ds,
				maxCharLimit: MaxPasteCharacters,
				uploadFolder: t.TempDir(),
			}
			s.routes()
			before := openFileDescriptors(t)

			body, contentType := encodeForm(t, tt.parts)
			r := httptest.NewRequest(http.MethodPost, "/", body)
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, r)

			if got, want := w.Code, tt.statusWant; got != want {
				t.Fatalf("status=%d, want=%d", got, want)
			}
			if leaked := openFileDescriptors(t) - before; leaked > 1 {
				t.Errorf("%d file descriptors leaked", leaked)
			}
			if w.Code != http.StatusOK {
				return
			}
			url := strings.TrimSpace(w.Body.String())
			if got := storedContents(t, ds, url[strings.LastIndex(url, "/")+1:]); got != tt.contents {
				t.Errorf("stored %d bytes, want the %d bytes of %q", len(got), len(tt.contents), tt.description)
			}
		})
	}
}

func TestIncompleteFormIsRejected(t *testing.T) {
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        test_sqlite.New(),
		maxCharLimit: MaxPasteCharacters,
	}
	s.routes()

	body, contentType := encodeForm(t, []formPart{{name: "_", contents: "complete text"}})
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body.Bytes()[:body.Len()-30]))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, r)
	if got, want := w.Code, http.StatusBadRequest; got != want {
		t.Errorf("status=%d, want=%d", got, want)
	}
}

func TestUploadsAndDownloadsKeepEveryByte(t *testing.T) {
	ds := test_sqlite.New()
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        ds,
		maxCharLimit: 6 * 1024 * 1024,
		uploadFolder: t.TempDir(),
	}
	s.routes()

	// The length of the pattern doesn't divide the sizes of the pieces, so mixed-up
	// pieces would show.
	pattern := "log line ä€😀 \x00 \xff\xfe\r\n"
	for _, size := range []int{
		1,
		maxUploadMemory - 1, maxUploadMemory, maxUploadMemory + 1,
		minDownloadPiece - 1, minDownloadPiece, minDownloadPiece + 1,
		3*minDownloadPiece + 5,
		maxDownloadPieces*minDownloadPiece + 1,
		6 * 1024 * 1024,
	} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			contents := strings.Repeat(pattern, size/len(pattern)+1)[:size]
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(contents)))
			if got, want := w.Code, http.StatusOK; got != want {
				t.Fatalf("upload: status=%d, want=%d", got, want)
			}
			path := "/" + strings.Split(w.Body.String(), `"`)[3]

			for _, method := range []string{http.MethodGet, http.MethodHead} {
				w := httptest.NewRecorder()
				s.router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
				if got, want := w.Code, http.StatusOK; got != want {
					t.Fatalf("%s: status=%d, want=%d", method, got, want)
				}
				if got, want := w.Header().Get("Content-Length"), strconv.Itoa(size); got != want {
					t.Errorf("%s: Content-Length=%s, want=%s", method, got, want)
				}
				if method == http.MethodGet && w.Body.String() != contents {
					t.Error("downloaded paste differs from the uploaded one")
				}
				if method == http.MethodHead && w.Body.Len() > 0 {
					t.Errorf("response to HEAD has a body of %d bytes", w.Body.Len())
				}
			}
		})
	}
}

func TestServerProblemsWithUploadsAreNotBlamedOnTheClient(t *testing.T) {
	s := defaultServer{
		router:       http.NewServeMux(),
		store:        test_sqlite.New(),
		maxCharLimit: MaxPasteCharacters,
		uploadFolder: filepath.Join(t.TempDir(), "missing"),
	}
	s.routes()

	large := strings.Repeat("A", maxUploadMemory+1)
	form, contentType := encodeForm(t, []formPart{{name: "_", filename: "a.log", contents: large}})
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPut, "/", strings.NewReader(large)),
		httptest.NewRequest(http.MethodPost, "/", form),
	} {
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, r)
		if got, want := w.Code, http.StatusInternalServerError; got != want {
			t.Errorf("%s: status=%d, want=%d", r.Method, got, want)
		}
	}
}

// shrinkingStore has only the first piece of an entry, even though the entry is
// supposed to be larger.
type shrinkingStore struct {
	store.Store
	err error
}

func (s shrinkingStore) ReadEntry(_ string, offset, length int64) ([]byte, int64, error) {
	if offset > 0 {
		return nil, 10 * minDownloadPiece, s.err
	}
	return bytes.Repeat([]byte("A"), int(length)), 10 * minDownloadPiece, nil
}

func TestDownloadStopsWhenTheRestIsMissing(t *testing.T) {
	for _, err := range []error{nil, errors.New("database unavailable"), store.EntryNotFoundError{ID: "x"}} {
		t.Run(fmt.Sprint(err), func(t *testing.T) {
			s := defaultServer{router: http.NewServeMux(), store: shrinkingStore{err: err}}
			s.routes()
			server := httptest.NewServer(s.router)
			defer server.Close()

			resp, err := http.Get(server.URL + "/12345678")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if _, err := io.ReadAll(resp.Body); err != io.ErrUnexpectedEOF {
				t.Errorf("err=%v, want the client to notice that the paste is incomplete", err)
			}
		})
	}
}

func TestLargeUploadsNeedOnlyTheDataFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	// In a container with a read-only file system, only the data folder is
	// writable, but not the system's folder for temporary files.
	t.Setenv("TMPDIR", "/missing")
	s := New(SiteProperties{}, 0, MaxPasteCharacters, sqlite.Options{})
	defer s.Close()

	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(strings.Repeat("A", 2*maxUploadMemory))))
	if got, want := w.Code, http.StatusOK; got != want {
		t.Errorf("status=%d, want=%d", got, want)
	}
}

// slowStore takes its time to save an entry, and counts how many entries it
// saves at the same time.
type slowStore struct {
	store.Store
	mu      sync.Mutex
	saving  int
	maximum int
}

func (s *slowStore) InsertEntry(string, string) error {
	s.mu.Lock()
	s.saving++
	s.maximum = max(s.maximum, s.saving)
	s.mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	s.mu.Lock()
	s.saving--
	s.mu.Unlock()
	return nil
}

func TestServerSavesOnlyAFewPastesAtTheSameTime(t *testing.T) {
	t.Chdir(t.TempDir())
	s := New(SiteProperties{}, 0, MaxPasteCharacters, sqlite.Options{}).(defaultServer)
	defer s.Close()
	slow := &slowStore{}
	s.store = slow
	s.router = http.NewServeMux()
	s.routes()

	var uploads sync.WaitGroup
	for range 20 {
		uploads.Go(func() {
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/", strings.NewReader("paste")))
			if got, want := w.Code, http.StatusOK; got != want {
				t.Errorf("status=%d, want=%d", got, want)
			}
		})
	}
	uploads.Wait()
	if got, want := slow.maximum, maxSimultaneousSaves; got != want {
		t.Errorf("saved %d pastes at the same time, want %d", got, want)
	}
}
