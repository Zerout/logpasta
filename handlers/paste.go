package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/Zerout/logpasta/random"
	"github.com/Zerout/logpasta/store"
)

// The server reads large pastes from the datastore in pieces while it sends
// them, so that slow clients don't make it keep whole pastes in memory. SQLite
// loads the whole paste again for each piece, so the pieces of very large pastes
// are larger, too.
const (
	minDownloadPiece  = 256 * 1024
	maxDownloadPieces = 8
)

type PastePutResponse struct {
	Id string `json:"id"`
}

func (s defaultServer) pasteGet() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		// Logs often contain secrets, so keep pastes out of the caches of
		// browsers and proxies, and out of search engines.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		// Pastes are untrusted. Even if a browser ever rendered one as a page,
		// it must not load anything or run scripts.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		piece, size, err := s.store.ReadEntry(id, 0, minDownloadPiece)
		if err != nil {
			if _, ok := errors.AsType[store.EntryNotFoundError](err); ok {
				http.Error(w, "entry not found", http.StatusNotFound)
				return
			}
			log.Printf("failed to retrieve entry %q from datastore: %v", shortenForLog(shortenEntryId(id)), err)
			http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
			return
		}

		// If the server can't send everything, the client notices that the
		// paste is incomplete, because it knows the size.
		w.Header().Set("Content-Length", fmt.Sprint(size))
		if r.Method == http.MethodHead {
			return
		}
		pieceSize := max(minDownloadPiece, size/maxDownloadPieces)
		for sent := int64(0); ; {
			if _, err := w.Write(piece); err != nil {
				log.Printf("failed to write response: %v", err)
				return
			}
			sent += int64(len(piece))
			if sent >= size {
				return
			}
			piece, _, err = s.store.ReadEntry(id, sent, pieceSize)
			if err != nil || len(piece) == 0 {
				log.Printf("failed to retrieve the rest of an entry from datastore: %v", err)
				return
			}
		}
	}
}

func (s defaultServer) pasteOptions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, PUT")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	}
}

func (s defaultServer) pastePut() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")

		paste := &upload{folder: s.uploadFolder}
		defer paste.close()
		if _, err := io.Copy(paste, http.MaxBytesReader(w, r.Body, s.maxCharLimit)); err != nil {
			respondToFailedUpload(w, err, "can't read request body")
			return
		}

		id, ok := s.savePaste(w, paste)
		if !ok {
			return
		}

		w.Header().Set("Content-Type", "application/json")
		resp := PastePutResponse{
			Id: id,
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("failed to write response: %v", err)
		}
	}
}

func (s defaultServer) pastePost() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, s.maxCharLimit+1024)
		paste := &upload{folder: s.uploadFolder}
		defer paste.close()
		if err := receiveForm(r, paste); err == errNoPasteInForm {
			respondToFailedUpload(w, err, "form data or file is required")
			return
		} else if err != nil {
			respondToFailedUpload(w, err, "no valid multipart/form-data found")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")

		id, ok := s.savePaste(w, paste)
		if !ok {
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		resultURL := fmt.Sprintf("%s/%s\n", s.baseURL(r), id)
		if _, err := w.Write([]byte(resultURL)); err != nil {
			log.Printf("failed to write response: %v", err)
		}
	}
}

// entryIdLength keeps links short, but makes them hard to guess, as knowing the
// ID is all it takes to read a paste: 10 characters have almost 60 bits of
// randomness. Pastes with shorter IDs from earlier versions stay available.
const entryIdLength = 10

func generateEntryId() string {
	return random.String(entryIdLength)
}

// savePaste stores a paste and returns its ID. If it can't, it responds with an
// error and reports false.
func (s defaultServer) savePaste(w http.ResponseWriter, paste *upload) (id string, ok bool) {
	if paste.size > s.maxCharLimit {
		log.Printf("Paste body was too long: %d characters", paste.size)
		http.Error(w, "body too long", http.StatusBadRequest)
		return "", false
	}

	// From here on, the whole paste is in memory, so handle only a few at the
	// same time. This doesn't depend on the client, so it takes only moments.
	if s.saves != nil {
		s.saves <- struct{}{}
		defer func() { <-s.saves }()
	}

	contents, err := paste.contents()
	if err != nil {
		respondToFailedUpload(w, err, "can't read request body")
		return "", false
	}
	if len(strings.TrimSpace(contents)) == 0 {
		log.Print("Paste body was empty")
		http.Error(w, "empty body", http.StatusBadRequest)
		return "", false
	}

	id = generateEntryId()
	if err := s.store.InsertEntry(id, contents); errors.Is(err, store.ErrFull) {
		log.Print("refused a paste, because all pastes together have reached the limit. Set LP_MAX_TOTAL_SIZE higher, or let pastes expire sooner with LP_EXPIRE_AFTER")
		http.Error(w, "storage is full, try again later", http.StatusInsufficientStorage)
		return "", false
	} else if err != nil {
		log.Printf("failed to save entry: %v", err)
		http.Error(w, "can't save entry", http.StatusInternalServerError)
		return "", false
	}
	log.Printf("saved entry of %d characters", len(contents))
	return id, true
}

// respondToFailedUpload blames the client with the given message, unless the
// server itself couldn't store the upload.
func respondToFailedUpload(w http.ResponseWriter, err error, message string) {
	// The error can quote what the client sent.
	log.Printf("failed to receive upload: %q", shortenForLog(err.Error()))
	if errors.Is(err, errTemporaryFile) {
		http.Error(w, "can't save entry", http.StatusInternalServerError)
		return
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		message = "body too long"
	}
	http.Error(w, message, http.StatusBadRequest)
}

// baseURL returns what the link to a new paste starts with. Without a configured
// address, that depends on the request, so a client can choose the host in the
// link that it gets back.
func (s defaultServer) baseURL(r *http.Request) string {
	if s.siteProps.BaseURL != "" {
		return s.siteProps.BaseURL
	}
	return baseURLFromRequest(r)
}

func baseURLFromRequest(r *http.Request) string {
	var scheme string
	// If we're running behind a proxy, assume that it's a TLS proxy.
	if r.TLS != nil || BehindProxy() {
		scheme = "https"
	} else {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
