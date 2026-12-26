package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Zerout/logpasta/handlers"
	"github.com/Zerout/logpasta/store/sqlite"
)

// shutdownTimeout is how long in-flight requests may take to finish after a
// stop signal. Docker kills containers 10 seconds after asking them to stop,
// and Litestream still needs time for its final sync after LogPasta exits.
const shutdownTimeout = 5 * time.Second

// defaultPerMinuteLimit lets people upload many files at once, but stops scripts
// that would fill up the disk.
const defaultPerMinuteLimit = 100

func main() {
	log.Print("Starting LogPasta server")

	title := flag.String("title", "LogPasta", "title for the site")
	subtitle := flag.String("subtitle",
		"A minimalist, open-source debug log upload service",
		"subtitle for the site")
	footer := flag.String("footer", "", "custom page footer (can contain HTML)")
	showDocs := flag.Bool("showdocs",
		true, "whether to display usage information on homepage")
	perMinuteLimit := flag.Int("perminutelimit",
		defaultPerMinuteLimit, "uploads that an IP may make in a burst, before it regains one per minute (0 means no limit)")
	maxPasteMiB := flag.Int64("maxsize", 2, "max file size as MiB")

	if err := setFlagsFromEnvironment(flag.CommandLine, os.Getenv); err != nil {
		log.Fatal(err)
	}
	for _, warning := range unknownVariables(os.Environ()) {
		log.Printf("WARNING: %s", warning)
	}
	flag.Parse()
	for _, warning := range optionWarnings(flag.Args(), *perMinuteLimit, *maxPasteMiB) {
		log.Printf("WARNING: %s", warning)
	}
	behindProxy := handlers.BehindProxy()
	clientIPHeader := os.Getenv("LP_CLIENT_IP_HEADER")
	for _, warning := range proxyWarnings(os.Getenv("LP_BEHIND_PROXY"), behindProxy, clientIPHeader) {
		log.Printf("WARNING: %s", warning)
	}
	baseURL, err := parseBaseURL(os.Getenv("LP_BASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	expireAfter, err := parseExpireAfter(os.Getenv("LP_EXPIRE_AFTER"))
	if err != nil {
		log.Fatal(err)
	}
	maxTotalSize, err := parseMaxTotalSize(os.Getenv("LP_MAX_TOTAL_SIZE"))
	if err != nil {
		log.Fatal(err)
	}
	if maxTotalSize != nil && *maxTotalSize != 0 && *maxTotalSize <= *maxPasteMiB*bytesPerMiB {
		log.Print("WARNING: LP_MAX_TOTAL_SIZE is so low that a single paste of the maximum size doesn't fit. Set it higher than LP_MAX_SIZE")
	}
	log.Print(settingsSummary(*perMinuteLimit, *maxPasteMiB, behindProxy, clientIPHeader, baseURL))

	maxCharLimit := *maxPasteMiB * bytesPerMiB

	server := handlers.New(handlers.SiteProperties{
		Title:      *title,
		Subtitle:   *subtitle,
		FooterHTML: *footer,
		ShowDocs:   *showDocs,
		BaseURL:    baseURL,
	}, *perMinuteLimit, maxCharLimit, sqlite.Options{
		// The Docker image runs Litestream when DB_REPLICA_URL is set, and
		// Litestream checkpoints the database itself.
		ExternalCheckpoints: os.Getenv("DB_REPLICA_URL") != "",
		ExpireAfter:         expireAfter,
		MaxTotalSize:        maxTotalSize,
	})
	http.Handle("/", newHandler(os.Stdout, server.Router(), behindProxy, clientIPHeader))

	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}
	httpServer := newHTTPServer(fmt.Sprintf(":%s", port), *maxPasteMiB)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.ListenAndServe()
	}()
	log.Printf("Listening on %s", port)

	select {
	case err := <-serveErr:
		log.Fatal(err)
	case <-ctx.Done():
	}
	// Restore default signal handling, so a second signal stops immediately.
	stop()

	log.Print("Shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("failed to finish in-flight requests: %v", err)
	}
	if err := server.Close(); err != nil {
		log.Printf("failed to close datastore: %v", err)
	}
}

// newHandler adds an access log to the server's routes. Behind a proxy, the log
// and the upload limit use the client IPs that the proxy reports.
func newHandler(accessLog io.Writer, routes http.Handler, behindProxy bool, clientIPHeader string) http.Handler {
	h := handlers.AccessLogHandler(accessLog, routes)
	if behindProxy {
		return handlers.ProxyIPHeadersHandler(h, clientIPHeader)
	}
	return handlers.WarnAboutProxy(h)
}

// newHTTPServer creates a server that serves http.DefaultServeMux with
// timeouts, so slow or idle clients can't hold connections open forever
// (e.g., slowloris attacks).
func newHTTPServer(addr string, maxPasteMiB int64) *http.Server {
	// Give each request at least five minutes, and a minute per MiB of the
	// maximum paste size, so large uploads still work on slow connections.
	requestTimeout := max(5*time.Minute, time.Duration(maxPasteMiB)*time.Minute)
	return &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       requestTimeout,
		WriteTimeout:      requestTimeout,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
}
