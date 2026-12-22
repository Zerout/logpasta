package handlers

import (
	"net/http"
)

func notFound() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Resource not found", http.StatusNotFound)
	}
}

func (s *defaultServer) routes() {
	s.router.HandleFunc("GET /favicon.ico", notFound())
	s.router.Handle("GET /static/", GetStaticFilesHandler())
	s.router.Handle("GET /static/js/logpaste.js", legacyEmbedScriptHandler())
	s.router.Handle("GET /{id}", s.transfers.Limit(s.pasteGet()))
	s.router.HandleFunc("OPTIONS /{$}", s.pasteOptions())
	s.router.Handle("PUT /{$}", s.ipRateLimiter.Limit(s.transfers.Limit(s.pastePut())))
	s.router.Handle("POST /{$}", s.ipRateLimiter.Limit(s.transfers.Limit(s.pastePost())))
	s.router.HandleFunc("GET /{$}", s.serveIndexPage())
}
