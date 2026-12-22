package handlers

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Zerout/logpasta/store/test_sqlite"
)

// pipeListener connects clients to a server without a network. Nothing buffers
// the data in between, so what a stuck client hasn't received yet is still in
// the server's memory, where the test can see it.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func (l pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l pipeListener) Close() error {
	close(l.closed)
	return nil
}

func (l pipeListener) Addr() net.Addr {
	return &net.TCPAddr{}
}

func (l pipeListener) connect(t *testing.T) net.Conn {
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close() })
	l.conns <- server
	return client
}

func usedMemory() int64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc)
}

func TestSlowClientsDoNotUseUpMemory(t *testing.T) {
	const (
		clients   = 50
		pasteSize = MaxPasteCharacters
		// Keeping each paste in memory would take 100 MiB.
		maxMemory = 30 * 1024 * 1024
	)
	paste := strings.Repeat("A", pasteSize)
	const id = "12345678"

	for _, tt := range []struct {
		description string
		getStuck    func(t *testing.T, conn net.Conn)
	}{
		{
			description: "uploads that never finish",
			getStuck: func(t *testing.T, conn net.Conn) {
				fmt.Fprintf(conn, "PUT / HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n", pasteSize)
				// This returns when the server has received everything.
				if _, err := io.WriteString(conn, paste[1:]); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			description: "downloads that the client doesn't read",
			getStuck: func(t *testing.T, conn net.Conn) {
				fmt.Fprintf(conn, "GET /%s HTTP/1.1\r\nHost: localhost\r\n\r\n", id)
				if _, err := io.ReadFull(conn, make([]byte, 1000)); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			ds := test_sqlite.New()
			if err := ds.InsertEntry(id, paste); err != nil {
				t.Fatal(err)
			}
			s := defaultServer{
				router:       http.NewServeMux(),
				store:        ds,
				maxCharLimit: MaxPasteCharacters,
				uploadFolder: t.TempDir(),
			}
			s.routes()
			listener := pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
			var requests sync.WaitGroup
			server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				defer requests.Done()
				s.Router().ServeHTTP(w, r)
			})}
			go server.Serve(listener)
			// Let all requests end, so that they don't use memory in the next test.
			defer requests.Wait()
			defer server.Close()

			before := usedMemory()
			for range clients {
				tt.getStuck(t, listener.connect(t))
			}
			if used := usedMemory() - before; used > maxMemory {
				t.Errorf("%d stuck clients use %d MiB of memory, want at most %d MiB",
					clients, used>>20, maxMemory>>20)
			}
		})
	}
}
