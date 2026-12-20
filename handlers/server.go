package handlers

import (
	"net/http"

	"github.com/mtlynch/logpaste/limit"
	"github.com/mtlynch/logpaste/store"
	"github.com/mtlynch/logpaste/store/sqlite"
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
	return forbidContentSniffing(s.router)
}

// forbidContentSniffing tells browsers to trust the Content-Type of every
// response, so that, for example, a text/plain paste is never treated as a
// script or HTML.
func forbidContentSniffing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// Close releases the server's datastore.
func (s defaultServer) Close() error {
	return s.store.Close()
}
