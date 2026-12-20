package limit

import (
	"log"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const RateLimitingDisabled = 0

// How often idle clients are removed from memory.
const sweepInterval = time.Minute

// IPRateLimiter limits requests per client IP. Its zero value is disabled.
//
// Each client gets a burst of perMinuteLimit requests, refilled at one request
// per minute.
type IPRateLimiter struct {
	perMinuteLimit int
	state          *limiterState
}

type limiterState struct {
	mu        sync.Mutex
	clients   map[string]*client
	lastSweep time.Time
	now       func() time.Time
}

type client struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func New(perMinuteLimit int) IPRateLimiter {
	return newWithClock(perMinuteLimit, time.Now)
}

func newWithClock(perMinuteLimit int, now func() time.Time) IPRateLimiter {
	return IPRateLimiter{
		perMinuteLimit: perMinuteLimit,
		state: &limiterState{
			clients:   make(map[string]*client),
			lastSweep: now(),
			now:       now,
		},
	}
}

func (iprl IPRateLimiter) Limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if iprl.perMinuteLimit == RateLimitingDisabled || iprl.state == nil {
			next.ServeHTTP(w, r)
			return
		}

		// Get the IP address for the current user.
		key, err := clientKey(r.RemoteAddr)
		if err != nil {
			log.Printf("Error retrieving user IP: %v", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		if !iprl.allow(key) {
			http.Error(w, "Too many requests. Wait a minute and try again", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// allow reports whether the client with the given key may make a request
// now, and records the request.
func (iprl IPRateLimiter) allow(key string) bool {
	s := iprl.state
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if now.Sub(s.lastSweep) >= sweepInterval {
		s.forgetIdleClients(now, iprl.refillTime())
		s.lastSweep = now
	}

	c, exists := s.clients[key]
	if !exists {
		c = &client{
			limiter: rate.NewLimiter(rate.Every(time.Minute), iprl.perMinuteLimit),
		}
		s.clients[key] = c
	}
	c.lastSeen = now
	return c.limiter.AllowN(now, 1)
}

// refillTime is how long an emptied bucket takes to become full again.
func (iprl IPRateLimiter) refillTime() time.Duration {
	return time.Duration(iprl.perMinuteLimit) * time.Minute
}

// forgetIdleClients removes clients that haven't made a request for at least
// idleTime. Their buckets are full again by then, so a fresh limiter behaves
// identically, and memory doesn't grow with every address ever seen.
func (s *limiterState) forgetIdleClients(now time.Time, idleTime time.Duration) {
	for key, c := range s.clients {
		if now.Sub(c.lastSeen) >= idleTime {
			delete(s.clients, key)
		}
	}
}

// clientCount returns the number of clients currently tracked.
func (iprl IPRateLimiter) clientCount() int {
	iprl.state.mu.Lock()
	defer iprl.state.mu.Unlock()
	return len(iprl.state.clients)
}

// clientKey returns the rate-limiting key for a remote address, which may be
// "ip:port" or a bare IP. IPv4-mapped IPv6 addresses count as IPv4. IPv6
// clients are grouped by /64 network, because a single IPv6 user usually
// controls a whole /64 and could otherwise evade the limit by switching
// addresses.
func clientKey(remoteAddr string) (string, error) {
	addr, err := parseIP(remoteAddr)
	if err != nil {
		return "", err
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String(), nil
	}
	network, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return "", err
	}
	return network.String(), nil
}

func parseIP(remoteAddr string) (netip.Addr, error) {
	if addrPort, err := netip.ParseAddrPort(remoteAddr); err == nil {
		return addrPort.Addr(), nil
	}
	return netip.ParseAddr(remoteAddr)
}
