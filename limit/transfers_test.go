package limit

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// slowServer is a handler whose requests take until the test finishes them.
type slowServer struct {
	mu      sync.Mutex
	running map[string]int
	finish  chan struct{}
}

func newSlowServer() *slowServer {
	return &slowServer{running: map[string]int{}, finish: make(chan struct{})}
}

func (s *slowServer) ServeHTTP(_ http.ResponseWriter, r *http.Request) {
	s.add(r.RemoteAddr, 1)
	defer s.add(r.RemoteAddr, -1)
	<-s.finish
}

func (s *slowServer) add(remoteAddr string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[remoteAddr] += n
	s.running["total"] += n
}

func (s *slowServer) count(remoteAddr string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[remoteAddr]
}

// request sends a request in the background and later stores its response.
func request(h http.Handler, remoteAddr string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	w.Code = 0
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remoteAddr
	go func() {
		h.ServeHTTP(w, r)
		if w.Code == 0 {
			w.Code = http.StatusOK
		}
	}()
	return w
}

const (
	alice = "192.0.2.1:1000"
	bob   = "192.0.2.2:1000"
)

func TestTransfersLetNobodyLockOutOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSlowServer()
		h := NewTransfers(8).Limit(s)

		for range 100 {
			request(h, alice)
		}
		synctest.Wait()
		if got, want := s.count(alice), 2; got != want {
			t.Fatalf("one client has %d transfers, want a quarter of 8, which is %d", got, want)
		}

		request(h, bob)
		synctest.Wait()
		if got, want := s.count(bob), 1; got != want {
			t.Fatalf("another client has %d transfers, want %d", got, want)
		}

		close(s.finish)
	})
}

func TestTransfersLimitTheTotal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSlowServer()
		h := NewTransfers(8).Limit(s)

		for _, remoteAddr := range []string{
			"192.0.2.1:1", "192.0.2.2:1", "192.0.2.3:1", "192.0.2.4:1", "192.0.2.5:1", "192.0.2.6:1",
		} {
			for range 10 {
				request(h, remoteAddr)
			}
		}
		synctest.Wait()
		if got, want := s.count("total"), 8; got != want {
			t.Fatalf("%d transfers are running, want %d", got, want)
		}

		close(s.finish)
	})
}

func TestTransfersWaitForTheirTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSlowServer()
		transfers := NewTransfers(4) // One transfer per client.
		h := transfers.Limit(s)

		first := request(h, alice)
		synctest.Wait()
		second := request(h, alice)
		time.Sleep(maxTransferWait / 2)
		synctest.Wait()
		if got, want := s.count(alice), 1; got != want {
			t.Fatalf("%d transfers are running, want %d", got, want)
		}

		s.finish <- struct{}{}
		synctest.Wait()
		if got, want := s.count(alice), 1; got != want {
			t.Fatalf("%d transfers are running after the first one finished, want %d", got, want)
		}
		s.finish <- struct{}{}
		synctest.Wait()

		for i, w := range []*httptest.ResponseRecorder{first, second} {
			if got, want := w.Code, http.StatusOK; got != want {
				t.Errorf("request %d: status=%d, want=%d", i+1, got, want)
			}
		}
		if got := len(transfers.state.clients); got != 0 {
			t.Errorf("%d clients are remembered after their last request, want 0", got)
		}
	})
}

func TestTransfersStopWaitingEventually(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSlowServer()
		transfers := NewTransfers(4) // One transfer per client.
		h := transfers.Limit(s)

		request(h, alice)
		synctest.Wait()
		tooMany := request(h, alice)
		time.Sleep(maxTransferWait + time.Second)
		synctest.Wait()

		if got, want := tooMany.Code, http.StatusServiceUnavailable; got != want {
			t.Errorf("status=%d, want=%d", got, want)
		}
		if tooMany.Header().Get("Retry-After") == "" {
			t.Error("response has no Retry-After header")
		}

		// The rejected request must not keep the next one from its turn.
		s.finish <- struct{}{}
		synctest.Wait()
		request(h, alice)
		synctest.Wait()
		if got, want := s.count(alice), 1; got != want {
			t.Errorf("%d transfers are running, want %d", got, want)
		}

		close(s.finish)
		synctest.Wait()
		if got := len(transfers.state.clients); got != 0 {
			t.Errorf("%d clients are remembered after their last request, want 0", got)
		}
	})
}

func TestTransfersCanBeDisabled(t *testing.T) {
	for _, transfers := range []Transfers{{}, NewTransfers(TransfersDisabled), NewTransfers(-1)} {
		synctest.Test(t, func(t *testing.T) {
			s := newSlowServer()
			h := transfers.Limit(s)
			for range 100 {
				request(h, alice)
			}
			synctest.Wait()
			if got, want := s.count(alice), 100; got != want {
				t.Errorf("%d transfers are running, want %d", got, want)
			}
			close(s.finish)
		})
	}
}
