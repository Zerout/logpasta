package sqlite

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mib = 1024 * 1024

func walSize(t *testing.T, dbPath string) int64 {
	t.Helper()
	info, err := os.Stat(dbPath + "-wal")
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// insertEntries writes enough entries to produce well over SQLite's default
// autocheckpoint threshold of 1000 pages in the write-ahead log.
func insertEntries(t *testing.T, s interface {
	InsertEntry(string, string) error
}, n int) {
	t.Helper()
	contents := strings.Repeat("log line\n", 500)
	for i := 0; i < n; i++ {
		if err := s.InsertEntry(fmt.Sprintf("id%06d", i), contents); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWriteAheadLogStaysSmallWithoutLitestream(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "store.db")
	s := NewWithOptions(dbPath, Options{})
	defer s.Close()

	insertEntries(t, s, 3000)

	if got := walSize(t, dbPath); got > 6*mib {
		t.Fatalf("write-ahead log is %d bytes, want it checkpointed to stay under 6 MiB", got)
	}
}

func TestLitestreamModeLeavesCheckpointsToLitestream(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "store.db")
	s := NewWithOptions(dbPath, Options{ExternalCheckpoints: true})
	defer s.Close()

	insertEntries(t, s, 3000)

	if got := walSize(t, dbPath); got < 10*mib {
		t.Fatalf("write-ahead log is %d bytes, want it left for Litestream to checkpoint (>10 MiB)", got)
	}
}

func TestStartupReclaimsWriteAheadLogLeftByOlderVersions(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "store.db")

	// Older versions never checkpointed. Build up a large log, and keep
	// another connection open so closing doesn't clean the log up.
	old := NewWithOptions(dbPath, Options{ExternalCheckpoints: true})
	insertEntries(t, old, 3000)
	other, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Ping(); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if got := walSize(t, dbPath); got < 10*mib {
		t.Fatalf("setup: write-ahead log is %d bytes, want >10 MiB", got)
	}

	s := NewWithOptions(dbPath, Options{})
	defer s.Close()

	if got := walSize(t, dbPath); got > 1*mib {
		t.Fatalf("write-ahead log is %d bytes after startup, want it truncated", got)
	}
	contents, _, err := s.ReadEntry("id002999", 0, 20)
	if err != nil {
		t.Fatalf("entry written before the restart is missing: %v", err)
	}
	if !strings.HasPrefix(string(contents), "log line") {
		t.Fatalf("unexpected contents %q", contents)
	}
}
