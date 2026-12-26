package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattn/go-sqlite3"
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

func TestEveryConnectionGetsTheSameSettings(t *testing.T) {
	for _, tt := range []struct {
		description        string
		options            Options
		autocheckpointWant int
	}{
		{
			description:        "with Litestream",
			options:            Options{ExternalCheckpoints: true},
			autocheckpointWant: 0,
		},
		{
			description:        "without Litestream",
			options:            Options{},
			autocheckpointWant: 1000, // SQLite's default.
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			s := NewWithOptions(filepath.Join(t.TempDir(), "store.db"), tt.options).(*db)
			defer s.Close()

			// Keep each connection open, so that the pool has to open the next.
			for i := 1; i <= 3; i++ {
				conn, err := s.ctx.Conn(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()

				for pragma, want := range map[string]string{
					"wal_autocheckpoint": fmt.Sprint(tt.autocheckpointWant),
					"busy_timeout":       "5000",
					"synchronous":        "1", // NORMAL.
					"journal_mode":       "wal",
				} {
					var got string
					if err := conn.QueryRowContext(context.Background(), "PRAGMA "+pragma).Scan(&got); err != nil {
						t.Fatal(err)
					}
					if got != want {
						t.Errorf("connection %d: %s=%s, want=%s", i, pragma, got, want)
					}
				}
			}
		})
	}
}

func TestOnlyTheServersUserCanReadNewDatabases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s := New(path)
	insertEntries(t, s, 1)
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := info.Mode().Perm(), fs.FileMode(0o600); got != want {
			t.Errorf("%s has the permissions %o, want %o", filepath.Base(file), got, want)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Other programs may rely on the permissions of an existing database.
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := New(path).Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := info.Mode().Perm(), fs.FileMode(0o640); got != want {
		t.Errorf("an existing database now has the permissions %o, want %o", got, want)
	}
}

func TestReadOnlyDatabaseIsNoticed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s := New(path).(*db)
	defer s.Close()
	insertEntries(t, s, 1)

	if err := tryWriting(s.ctx); err != nil {
		t.Errorf("writable database: %v", err)
	}
	var tables int
	if err := s.ctx.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'write_test'").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Error("the test for write access changed the database")
	}

	readOnly := sql.OpenDB(connector{path: "file:" + path + "?mode=ro"})
	defer readOnly.Close()
	if err := tryWriting(readOnly); !isAccessError(err) {
		t.Errorf("read-only database: err=%v, want an access error", err)
	}
}

func TestStartupWarnsAboutReadOnlyDatabase(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to read-only files")
	}
	path := filepath.Join(t.TempDir(), "store.db")
	if err := New(path).Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(previous)
	s := New(path)
	defer s.Close()

	if want := "WARNING: every upload will fail"; !strings.Contains(out.String(), want) {
		t.Errorf("log %q does not contain %q", out.String(), want)
	}
}

func TestErrorsExplainMissingAccess(t *testing.T) {
	const hint = "needs write access to data/store.db"
	for _, tt := range []struct {
		description string
		err         error
		hintWant    bool
	}{
		{description: "folder can't be created", err: &fs.PathError{Op: "mkdir", Path: "data", Err: fs.ErrPermission}, hintWant: true},
		{description: "file can't be created", err: sqlite3.Error{Code: sqlite3.ErrCantOpen}, hintWant: true},
		{description: "file is read-only", err: sqlite3.Error{Code: sqlite3.ErrReadonly}, hintWant: true},
		{description: "database is locked", err: sqlite3.Error{Code: sqlite3.ErrBusy}},
		{description: "database is damaged", err: sqlite3.Error{Code: sqlite3.ErrCorrupt}},
		{description: "file isn't a database", err: sqlite3.Error{Code: sqlite3.ErrNotADB}},
	} {
		t.Run(tt.description, func(t *testing.T) {
			got := explainAccessError(tt.err, "data/store.db")
			if !strings.Contains(got, tt.err.Error()) {
				t.Errorf("%q does not contain the error %q", got, tt.err)
			}
			if strings.Contains(got, hint) != tt.hintWant {
				t.Errorf("%q: mentions access=%v, want=%v", got, !tt.hintWant, tt.hintWant)
			}
		})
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
