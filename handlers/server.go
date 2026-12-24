package handlers

import (
	"net/http"

	"github.com/Zerout/logpasta/limit"
	"github.com/Zerout/logpasta/store"
	"github.com/Zerout/logpasta/store/sqlite"
)

// maxSimultaneousSaves limits how many uploaded pastes are completely in memory
// at the same time. SQLite writes only one at a time, so a second one can get
// ready meanwhile, but more wouldn't help.
const maxSimultaneousSaves = 2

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
		uploadFolder:  "data",
		saves:         make(chan struct{}, maxSimultaneousSaves),
	}
	deleteLeftoverUploads(s.uploadFolder)
	s.routes()
	return s
}

type SiteProperties struct {
	Title      string
	Subtitle   string
	FooterHTML string
	ShowDocs   bool
	// BaseURL is what links to new pastes start with, without a slash at the
	// end. If it is empty, links use the host that the client asked for.
	BaseURL string
}

type defaultServer struct {
	router        *http.ServeMux
	store         store.Store
	siteProps     SiteProperties
	ipRateLimiter limit.IPRateLimiter
	maxCharLimit  int64
	// uploadFolder is where large uploads are kept while they arrive. The
	// default is the system's folder for temporary files.
	uploadFolder string
	// saves holds an item for each paste that is being saved, up to its
	// capacity. If it is nil, there is no limit.
	saves chan struct{}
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
		// Other sites must not show this server's pages as part of their own.
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// Close releases the server's datastore.
func (s defaultServer) Close() error {
	return s.store.Close()
}
