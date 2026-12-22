package handlers

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/*
var staticFiles embed.FS

// CachingFileServer wraps an http.Handler to add caching headers
func CachingFileServer(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Add cache control headers
		w.Header().Set("Cache-Control", "public, max-age=604800") // 1 week

		// Let the original handler serve the file
		// The FileServer will handle Last-Modified and If-Modified-Since automatically
		h.ServeHTTP(w, r)
	})
}

// filesOnlyFS hides everything but regular files, so that directories don't get
// a listing, and malformed paths are not found instead of a server error.
type filesOnlyFS struct {
	fs.FS
}

func (f filesOnlyFS) Open(name string) (fs.File, error) {
	info, err := fs.Stat(f.FS, name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f.FS.Open(name)
}

// legacyEmbedScriptHandler serves logpasta.js at the script's old LogPaste URL,
// so pages that embed /static/js/logpaste.js keep working.
func legacyEmbedScriptHandler() http.Handler {
	files := GetStaticFilesHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		renamed := r.Clone(r.Context())
		renamed.URL.Path = "/static/js/logpasta.js"
		renamed.URL.RawPath = ""
		files.ServeHTTP(w, renamed)
	})
}

// GetStaticFilesHandler returns an http.Handler that serves static files from the embedded filesystem
func GetStaticFilesHandler() http.Handler {
	// Get the static subdirectory as a filesystem
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}

	// Create a file server for the static files
	fileServer := http.FileServer(http.FS(filesOnlyFS{staticFS}))

	// Strip the /static/ prefix from the request path before passing to the file server
	// This is necessary because the URL path includes /static/ but our embedded filesystem
	// already has the files under the "static" directory
	handler := http.StripPrefix("/static/", fileServer)

	// Wrap the handler with our caching middleware
	return CachingFileServer(handler)
}
