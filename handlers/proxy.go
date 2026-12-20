package handlers

import (
	"net/http"
	"net/netip"
	"strings"
)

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
// request's host and scheme are never changed.
func ProxyIPHeadersHandler(next http.Handler, clientIPHeader string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip, ok := clientIPFromHeaders(r.Header, clientIPHeader); ok {
			// Keep the "ip:port" form that net/http uses for RemoteAddr.
			r.RemoteAddr = netip.AddrPortFrom(ip, 0).String()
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
	last := strings.TrimSpace(entries[len(entries)-1])
	if addrPort, err := netip.ParseAddrPort(last); err == nil {
		return addrPort.Addr().Unmap(), true
	}
	if addr, err := netip.ParseAddr(last); err == nil {
		return addr.Unmap(), true
	}
	return netip.Addr{}, false
}
