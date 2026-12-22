package handlers

import (
	"net/http"

	"github.com/Zerout/logpasta/limit"
	"github.com/Zerout/logpasta/store"
	"github.com/Zerout/logpasta/store/sqlite"
)

type Server interface {
	Router() http.Handler
	Close() error
}

func New(sp SiteProperties, perMinuteLimit int, maxCharLimit int64, storeOpts sqlite.Options) Server {
	s := defaultServer{
		router:        http.NewServeMux(),
		store:         sqlite.NewWithOptions("data/store.db", storeOpts),
		siteProps:     sp,
		ipRateLimiter: limit.New(perMinuteLimit),
		maxCharLimit:  maxCharLimit,
	}
	s.routes()
	return s
}

type SiteProperties struct {
	Title      string
	Subtitle   string
	FooterHTML string
	ShowDocs   bool
}

type defaultServer struct {
	router        *http.ServeMux
	store         store.Store
	siteProps     SiteProperties
	ipRateLimiter limit.IPRateLimiter
	maxCharLimit  int64
}

// Router returns the underlying router interface for the server.
func (s defaultServer) Router() http.Handler {
	return setSecurityHeaders(s.router)
}

// setSecurityHeaders sets the headers that every response needs.
func setSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Browsers must trust the Content-Type, so that, for example, a
		// text/plain paste is never treated as a script or HTML.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Links to other sites must not tell them this server's address.
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// Close releases the server's datastore.
func (s defaultServer) Close() error {
	return s.store.Close()
}
