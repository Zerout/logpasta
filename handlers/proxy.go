package handlers

import (
	"log"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
)

// BehindProxy reports whether the LP_BEHIND_PROXY environment variable says that
// clients can reach the server only through a reverse proxy.
//
// Values that say no, such as "false", count as not set. Trusting a proxy's
// headers when there is no proxy lets clients forge their IP address, and so
// evade the upload limit.
func BehindProxy() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LP_BEHIND_PROXY"))) {
	case "", "0", "f", "false", "n", "no", "off":
		return false
	}
	return true
}

// WarnAboutProxy logs a warning when the first request seems to come through a
// reverse proxy. It is for servers that aren't supposed to be behind one: they
// would see only the proxy's address, and treat all visitors as a single client.
//
// Visitors can send the same headers without a proxy, so the warning must not
// lead operators to trust them blindly.
func WarnAboutProxy(next http.Handler) http.Handler {
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, header := range []string{"X-Forwarded-For", "X-Real-IP"} {
			if r.Header.Get(header) == "" {
				continue
			}
			once.Do(func() {
				log.Printf("WARNING: a request has the header %s, which reverse proxies add. "+
					"If visitors can reach LogPasta only through your proxy, set LP_BEHIND_PROXY=y, or the log and the upload limit can't tell them apart. "+
					"If you don't use a proxy, ignore this warning: a visitor sent the header, and LP_BEHIND_PROXY=y would let visitors fake their address", header)
			})
		}
		next.ServeHTTP(w, r)
	})
}

// ProxyIPHeadersHandler replaces each request's RemoteAddr with the client IP
// reported by a reverse proxy. Only use it when the server is reachable solely
// through that proxy; otherwise clients can set these headers themselves.
//
// If clientIPHeader is set (e.g., "X-Real-IP"), only that header is used. The
// proxy must set it itself, overwriting any value the client sent. Otherwise,
// the client IP is the last X-Forwarded-For entry, which is the one added by
// the nearest proxy (earlier entries come from the client and can be forged),
// falling back to X-Real-IP.
//
// The value must be a valid IP address, or the TCP peer address is kept. The
// first time that happens, the handler logs a warning: if the proxy doesn't
// report addresses, all visitors look like a single client. The request's host
// and scheme are never changed.
func ProxyIPHeadersHandler(next http.Handler, clientIPHeader string) http.Handler {
	expected := "X-Forwarded-For or X-Real-IP"
	if clientIPHeader != "" {
		expected = clientIPHeader
	}
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip, ok := clientIPFromHeaders(r.Header, clientIPHeader); ok {
			// Keep the "ip:port" form that net/http uses for RemoteAddr.
			r.RemoteAddr = netip.AddrPortFrom(ip, 0).String()
		} else {
			once.Do(func() {
				log.Printf("WARNING: a request arrived without a visitor's address in the header %s. "+
					"If it came through your reverse proxy, the proxy must send this header, or the log and the upload limit can't tell visitors apart. "+
					"The section \"Behind a reverse proxy\" in the README explains how. "+
					"If it came from somewhere else, such as a health check, ignore this warning", expected)
			})
		}
		next.ServeHTTP(w, r)
	})
}

func clientIPFromHeaders(h http.Header, clientIPHeader string) (netip.Addr, bool) {
	if clientIPHeader != "" {
		return lastIP(h.Values(clientIPHeader))
	}
	if forwardedFor := h.Values("X-Forwarded-For"); strings.TrimSpace(strings.Join(forwardedFor, "")) != "" {
		return lastIP(forwardedFor)
	}
	return lastIP(h.Values("X-Real-IP"))
}

// lastIP parses the last entry of a comma-separated header, which may span
// several header lines. The entry may include a port.
func lastIP(values []string) (netip.Addr, bool) {
	entries := strings.Split(strings.Join(values, ","), ",")
	addr, err := parseIP(strings.TrimSpace(entries[len(entries)-1]))
	// A proxy never reports a client IP with an IPv6 zone (as in fe80::1%eth0),
	// and netip accepts any text as a zone, which would then reach the logs.
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func parseIP(s string) (netip.Addr, error) {
	if addrPort, err := netip.ParseAddrPort(s); err == nil {
		return addrPort.Addr(), nil
	}
	return netip.ParseAddr(s)
}
