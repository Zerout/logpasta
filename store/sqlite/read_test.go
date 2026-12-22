package sqlite

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/store"
)

func TestReadEntryInPieces(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "store.db"))
	defer s.Close()

	for description, contents := range map[string]string{
		"plain text":               "0123456789",
		"characters of many bytes": "aä€😀b",
		"zero bytes":               "ab\x00cd\x00\x00e",
		"invalid UTF-8":            "a\xff\xfe\xc3b",
		"larger than a page":       strings.Repeat("0123456789", 5000),
	} {
		t.Run(description, func(t *testing.T) {
			id := description
			if err := s.InsertEntry(id, contents); err != nil {
				t.Fatal(err)
			}
			for _, length := range []int64{1, 3, 4096, 1 << 20} {
				if length < 4096 && len(contents) > 100 {
					continue // Would take thousands of reads.
				}
				var got bytes.Buffer
				for {
					piece, size, err := s.ReadEntry(id, int64(got.Len()), length)
					if err != nil {
						t.Fatal(err)
					}
					if want := int64(len(contents)); size != want {
						t.Fatalf("size=%d, want=%d", size, want)
					}
					if int64(len(piece)) > length {
						t.Fatalf("piece has %d bytes, want at most %d", len(piece), length)
					}
					if len(piece) == 0 {
						break
					}
					got.Write(piece)
				}
				if got.String() != contents {
					t.Errorf("in pieces of %d bytes: contents differ from what was stored", length)
				}
			}
		})
	}
}

func TestDatabaseConnectionsAreLimited(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "store.db")).(*db)
	defer s.Close()

	if got, want := s.ctx.Stats().MaxOpenConnections, maxConnections; got != want {
		t.Errorf("at most %d connections can be open, want %d", got, want)
	}
}

func TestReadEntryNotFound(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "store.db"))
	defer s.Close()

	_, _, err := s.ReadEntry("missing", 0, 10)
	if _, ok := errors.AsType[store.EntryNotFoundError](err); !ok {
		t.Errorf("err=%v, want an EntryNotFoundError", err)
	}
}
