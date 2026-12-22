package limit

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"
)

// TransfersDisabled is the total for NewTransfers that means no limit.
const TransfersDisabled = 0

// maxTransferWait is how long a request may wait for its turn. It is shorter
// than the time after which most reverse proxies give up on a request.
const maxTransferWait = 30 * time.Second

// Transfers limits how many pastes clients upload and download at the same
// time. The server keeps a whole paste in memory until the client has sent or
// received all of it, so without a limit, a few hundred slow clients could use
// up all memory.
//
// Each client may use a quarter of the total, so that one client can't lock out
// everyone else. Requests over a limit wait for their turn instead of failing
// right away, as most transfers take only moments.
//
// Its zero value is disabled.
type Transfers struct {
	state *transfersState
}

type transfersState struct {
	total     chan struct{}
	perClient int
	maxWait   time.Duration

	mu      sync.Mutex
	clients map[string]*transferringClient
}

type transferringClient struct {
	transfers chan struct{}
	// requests counts the client's requests, including the waiting ones.
	requests int
}

// NewTransfers returns a limit of total simultaneous transfers.
func NewTransfers(total int) Transfers {
	return newTransfersWithWait(total, maxTransferWait)
}

func newTransfersWithWait(total int, maxWait time.Duration) Transfers {
	if total <= TransfersDisabled {
		return Transfers{}
	}
	return Transfers{
		state: &transfersState{
			total:     make(chan struct{}, total),
			perClient: max(1, total/4),
			maxWait:   maxWait,
			clients:   make(map[string]*transferringClient),
		},
	}
}

// Limit makes requests to next count as transfers.
func (t Transfers) Limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t.state == nil {
			next.ServeHTTP(w, r)
			return
		}

		key, err := clientKey(r.RemoteAddr)
		if err != nil {
			log.Printf("Error retrieving user IP: %v", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		finish, ok := t.state.start(r.Context(), key)
		if !ok {
			w.Header().Set("Retry-After", "30")
			http.Error(w, "Too many uploads and downloads at the moment. Try again later", http.StatusServiceUnavailable)
			return
		}
		defer finish()

		next.ServeHTTP(w, r)
	})
}

// start waits until the client may start a transfer. It reports false if that
// takes too long. Otherwise, the caller must call finish after the transfer.
func (s *transfersState) start(ctx context.Context, key string) (finish func(), ok bool) {
	ctx, cancel := context.WithTimeout(ctx, s.maxWait)
	defer cancel()

	// Wait for the client's own turn first, so that a client with many requests
	// never takes up more than its share of the total, not even by waiting.
	c := s.addRequest(key)
	select {
	case c.transfers <- struct{}{}:
	case <-ctx.Done():
		s.removeRequest(key, c)
		return nil, false
	}

	select {
	case s.total <- struct{}{}:
	case <-ctx.Done():
		<-c.transfers
		s.removeRequest(key, c)
		return nil, false
	}

	return func() {
		<-s.total
		<-c.transfers
		s.removeRequest(key, c)
	}, true
}

func (s *transfersState) addRequest(key string) *transferringClient {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, exists := s.clients[key]
	if !exists {
		c = &transferringClient{transfers: make(chan struct{}, s.perClient)}
		s.clients[key] = c
	}
	c.requests++
	return c
}

// removeRequest forgets clients without any requests, so that memory doesn't
// grow with every address ever seen.
func (s *transfersState) removeRequest(key string, c *transferringClient) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c.requests--
	if c.requests == 0 {
		delete(s.clients, key)
	}
}
