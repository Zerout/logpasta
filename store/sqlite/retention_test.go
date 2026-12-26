package sqlite

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zerout/logpasta/store"
)

func open(t *testing.T, path string, opts Options) *db {
	t.Helper()
	d := NewWithOptions(path, opts).(*db)
	t.Cleanup(func() {
		select {
		case <-d.closing:
		default:
			closeStore(t, d)
		}
	})
	return d
}

func closeStore(t *testing.T, d *db) {
	t.Helper()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

// createOldDatabase creates a database like LogPasta 0.4.6 did.
func createOldDatabase(t *testing.T, creationTimes ...string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "store.db")
	ctx, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ctx.Close()
	schema, err := migrationsFs.ReadFile("migrations/001-create-entries-table.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.Exec(string(schema) + "; PRAGMA user_version = 1;"); err != nil {
		t.Fatal(err)
	}
	for i, creationTime := range creationTimes {
		if _, err := ctx.Exec("INSERT INTO entries VALUES (?, ?, ?)", fmt.Sprintf("old%d", i), creationTime, "old entry"); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func exists(t *testing.T, d *db, id string) bool {
	t.Helper()
	_, _, err := d.ReadEntry(id, 0, 100)
	if _, ok := errors.AsType[store.EntryNotFoundError](err); ok {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func TestUpdateNeverDeletesEntriesByItself(t *testing.T) {
	path := createOldDatabase(t, "2021-03-04T05:06:07Z", "2026-12-01T00:00:00+02:00")

	// The decision must survive a restart, also with newer entries.
	for restart := range 3 {
		d := open(t, path, Options{})
		if d.expireAfter != 0 || d.maxTotalSize != 0 {
			t.Fatalf("limits=%v, %d, want none", d.expireAfter, d.maxTotalSize)
		}
		if err := d.InsertEntry(fmt.Sprintf("new%d", restart), "new entry"); err != nil {
			t.Fatal(err)
		}
		if deleted, err := d.deleteExpired(); err != nil || deleted != 0 {
			t.Fatalf("deleted %d entries (error: %v), want 0", deleted, err)
		}
		if !exists(t, d, "old0") || !exists(t, d, "old1") {
			t.Fatal("an old entry is gone")
		}
		closeStore(t, d)
	}
}

func TestNewInstallationsHaveLimits(t *testing.T) {
	for _, tt := range []struct {
		description string
		path        string
	}{
		{description: "no database yet", path: filepath.Join(t.TempDir(), "store.db")},
		{description: "database of an earlier version without entries", path: createOldDatabase(t)},
	} {
		t.Run(tt.description, func(t *testing.T) {
			for range 2 {
				d := open(t, tt.path, Options{})
				if got, want := d.expireAfter, 48*time.Hour; got != want {
					t.Errorf("expireAfter=%v, want=%v", got, want)
				}
				if got, want := d.maxTotalSize, int64(2048*mib); got != want {
					t.Errorf("maxTotalSize=%d, want=%d", got, want)
				}
				if err := d.InsertEntry(fmt.Sprint(time.Now().UnixNano()), "entry"); err != nil {
					t.Fatal(err)
				}
				closeStore(t, d)
			}
		})
	}
}

func TestOperatorOverridesLimits(t *testing.T) {
	never, noLimit := time.Duration(0), int64(0)
	hour, size := time.Hour, int64(5*mib)
	d := open(t, filepath.Join(t.TempDir(), "store.db"), Options{ExpireAfter: &never, MaxTotalSize: &noLimit})
	if d.expireAfter != 0 || d.maxTotalSize != 0 {
		t.Errorf("limits=%v, %d, want none", d.expireAfter, d.maxTotalSize)
	}
	d = open(t, createOldDatabase(t, "2021-03-04T05:06:07Z"), Options{ExpireAfter: &hour, MaxTotalSize: &size})
	if d.expireAfter != hour || d.maxTotalSize != size {
		t.Errorf("limits=%v, %d, want %v, %d", d.expireAfter, d.maxTotalSize, hour, size)
	}
	if exists(t, d, "old0") {
		t.Error("an expired entry is still available")
	}
}

func TestEntriesExpireOnTime(t *testing.T) {
	d := open(t, filepath.Join(t.TempDir(), "store.db"), Options{})
	start := time.Date(2027, 1, 2, 3, 4, 5, 0, time.FixedZone("", 2*60*60))
	now := start
	d.now = func() time.Time { return now }
	const n = 2*cleanupBatch + 5
	for i := range n {
		if err := d.InsertEntry(fmt.Sprintf("a%d", i), "entry"); err != nil {
			t.Fatal(err)
		}
	}
	now = start.Add(time.Hour)
	if err := d.InsertEntry("later", "entry"); err != nil {
		t.Fatal(err)
	}

	now = start.Add(48*time.Hour - time.Second).UTC()
	if !exists(t, d, "a0") {
		t.Error("the entry expired too early")
	}
	if deleted, err := d.deleteExpired(); err != nil || deleted != 0 {
		t.Errorf("deleted %d entries too early (error: %v)", deleted, err)
	}

	now = start.Add(48 * time.Hour).UTC()
	if exists(t, d, "a0") {
		t.Error("the entry is still available after it expired")
	}
	if deleted, err := d.deleteExpired(); err != nil || deleted != n {
		t.Errorf("deleted %d entries (error: %v), want %d", deleted, err, n)
	}
	if !exists(t, d, "later") {
		t.Error("a newer entry is gone")
	}
}

func TestEntriesWithUnclearAgeAreKept(t *testing.T) {
	hour := time.Hour
	d := open(t, createOldDatabase(t, "yesterday", ""), Options{ExpireAfter: &hour})

	if deleted, err := d.deleteExpired(); err != nil || deleted != 0 {
		t.Errorf("deleted %d entries (error: %v), want 0", deleted, err)
	}
	if !exists(t, d, "old0") || !exists(t, d, "old1") {
		t.Error("an entry is gone")
	}
}

func TestFullStoreRefusesNewEntriesUntilOldOnesExpire(t *testing.T) {
	size := int64(2 * mib)
	d := open(t, filepath.Join(t.TempDir(), "store.db"), Options{MaxTotalSize: &size})
	now := time.Now()
	d.now = func() time.Time { return now }
	contents := strings.Repeat("a", 100*1024)

	saved := 0
	var err error
	for ; saved < 100; saved++ {
		if err = d.InsertEntry(fmt.Sprintf("a%d", saved), contents); err != nil {
			break
		}
	}
	if !errors.Is(err, store.ErrFull) {
		t.Fatalf("error=%v, want=%v", err, store.ErrFull)
	}
	if saved < 17 || saved > 20 {
		t.Errorf("saved %d entries of 100 KiB, want almost 20", saved)
	}
	if !exists(t, d, "a0") {
		t.Error("an existing entry is gone")
	}

	now = now.Add(DefaultExpireAfter)
	if _, err := d.deleteExpired(); err != nil {
		t.Fatal(err)
	}
	if err := d.InsertEntry("new", contents); err != nil {
		t.Errorf("failed to save an entry after the old ones expired: %v", err)
	}
}

func TestExpiredEntriesAreOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	d := open(t, path, Options{})
	now := time.Now()
	d.now = func() time.Time { return now }
	if err := d.InsertEntry("a", strings.Repeat("password=hunter2 ", 5000)); err != nil {
		t.Fatal(err)
	}
	now = now.Add(DefaultExpireAfter)
	if _, err := d.deleteExpired(); err != nil {
		t.Fatal(err)
	}
	closeStore(t, d)

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(contents, []byte("hunter2")) {
		t.Error("the database file still contains the expired entry")
	}
}

func TestFindingExpiredEntriesUsesTheIndex(t *testing.T) {
	d := open(t, filepath.Join(t.TempDir(), "store.db"), Options{})
	var id, parent, unused int
	var plan string
	if err := d.ctx.QueryRow("EXPLAIN QUERY PLAN SELECT id FROM entries WHERE "+creationSeconds+" <= ? LIMIT 5", 1).
		Scan(&id, &parent, &unused, &plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "entries_creation_seconds") {
		t.Errorf("SQLite reads all entries: %s", plan)
	}
}

func TestDescribeLimits(t *testing.T) {
	for expireAfter, want := range map[time.Duration]string{
		0:                "pastes never expire",
		48 * time.Hour:   "pastes expire after 48h",
		90 * time.Minute: "pastes expire after 1h30m",
		10 * time.Minute: "pastes expire after 10m",
		90 * time.Second: "pastes expire after 1m30s",
	} {
		if got := describeExpiry(expireAfter); got != want {
			t.Errorf("got=%q, want=%q", got, want)
		}
	}
	if got, want := describeTotalSize(2048*mib), "up to 2048 MiB for all pastes together"; got != want {
		t.Errorf("got=%q, want=%q", got, want)
	}
}
