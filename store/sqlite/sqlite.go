package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/mattn/go-sqlite3"

	"github.com/Zerout/logpasta/store"
)

type db struct {
	ctx *sql.DB
	// Entries expire after this time. 0 means never.
	expireAfter time.Duration
	// maxTotalSize is the maximum size of all entries in bytes. 0 means no limit.
	maxTotalSize int64
	now          func() time.Time
	closing      chan struct{}
	cleanupDone  chan struct{}
}

// maxConnections leaves some connections for reading while others wait for
// their turn to write.
const maxConnections = 4

// Options controls how the database is opened.
type Options struct {
	// ExternalCheckpoints means another process (Litestream) checkpoints the
	// write-ahead log, so SQLite's automatic checkpoints are turned off, as
	// Litestream recommends. Without such a process, the write-ahead log would
	// grow forever, so leave this off when Litestream isn't running.
	ExternalCheckpoints bool
	// ExpireAfter is how long entries are kept, or 0 to keep them forever. If it
	// is nil, the default depends on the age of the installation.
	ExpireAfter *time.Duration
	// MaxTotalSize is the maximum size of all entries in bytes, or 0 for no
	// limit. If it is nil, the default depends on the age of the installation.
	MaxTotalSize *int64
}

func New(path string) store.Store {
	return NewWithOptions(path, Options{})
}

func NewWithOptions(path string, opts Options) store.Store {
	ensureDirExists(filepath.Dir(path))

	// Apply Litestream recommendations: https://litestream.io/tips/
	// Logs often contain secrets, so overwrite expired entries with zeros.
	connectionPragmas := `
PRAGMA busy_timeout = 5000;
PRAGMA synchronous = NORMAL;
PRAGMA secure_delete = ON;`
	if opts.ExternalCheckpoints {
		connectionPragmas += `
PRAGMA wal_autocheckpoint = 0;`
	}
	ctx := sql.OpenDB(connector{path: path, pragmas: connectionPragmas})

	// Unlike the settings above, SQLite stores this one in the database file.
	if _, err := ctx.Exec("PRAGMA journal_mode = WAL;"); err != nil {
		log.Fatalf("failed to open the database: %s", explainAccessError(err, path+" and everything in its folder"))
	}
	if err := tryWriting(ctx); isAccessError(err) {
		log.Printf("WARNING: every upload will fail: %s", explainAccessError(err, path+" and everything in its folder"))
	}

	if !opts.ExternalCheckpoints {
		// Earlier versions always disabled automatic checkpoints, so the
		// write-ahead log of a database used without Litestream may have grown
		// large. Fold it into the database and shrink it back to empty.
		if _, err := ctx.Exec("PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
			log.Printf("failed to checkpoint write-ahead log: %v", err)
		}
	}

	// SQLite loads an entry completely, even to return only a piece of it, so
	// limit how many it handles at the same time.
	ctx.SetMaxOpenConns(maxConnections)

	applyMigrations(ctx)

	d := &db{
		ctx:         ctx,
		now:         time.Now,
		closing:     make(chan struct{}),
		cleanupDone: make(chan struct{}),
	}
	if err := d.resolveLimits(opts); err != nil {
		log.Fatalf("failed to read the settings of this installation: %v", err)
	}
	go d.deleteExpiredRegularly()
	return d
}

func (d *db) ReadEntry(id string, offset, length int64) (piece []byte, size int64, err error) {
	// For text, substr counts characters. For a blob, it counts bytes, and it
	// doesn't stop at a zero byte. SQLite counts from 1.
	if err := d.ctx.QueryRow(`
	SELECT
		octet_length(contents),
		substr(CAST(contents AS BLOB), ?, ?)
	FROM
		entries
	WHERE
		id = ? AND
		(`+creationSeconds+` <= ?) IS NOT TRUE`, offset+1, length, id, d.expiredUntil()).Scan(&size, &piece); err != nil {
		if err == sql.ErrNoRows {
			return nil, 0, store.EntryNotFoundError{ID: id}
		}
		return nil, 0, err
	}
	return piece, size, nil
}

func (d *db) InsertEntry(id string, contents string) error {
	if d.maxTotalSize != 0 {
		size, err := d.totalSize()
		if err != nil {
			return err
		}
		if size+int64(len(contents)) > d.maxTotalSize {
			return store.ErrFull
		}
	}
	_, err := d.ctx.Exec(`
	INSERT INTO entries(
		id,
		creation_time,
		contents)
	values(?,?,?)`, id, d.now().Format(time.RFC3339), contents)
	return err
}

func (d *db) Close() error {
	close(d.closing)
	<-d.cleanupDone
	return d.ctx.Close()
}

func ensureDirExists(dir string) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		// Pastes are private data: only the server's user may read them.
		if err := os.Mkdir(dir, 0o700); err != nil {
			log.Fatalf("failed to create the data folder: %s", explainAccessError(err, "the folder that it belongs in"))
		}
	}
}

// connector opens connections to a SQLite database. The database/sql package
// opens several of them when requests overlap, and SQLite forgets most settings
// when a connection closes, so each new connection has to apply them itself.
type connector struct {
	path    string
	pragmas string
}

func (c connector) Connect(context.Context) (driver.Conn, error) {
	d := sqlite3.SQLiteDriver{
		ConnectHook: func(conn *sqlite3.SQLiteConn) error {
			_, err := conn.Exec(c.pragmas, nil)
			return err
		},
	}
	return d.Open(c.path)
}

func (c connector) Driver() driver.Driver {
	return &sqlite3.SQLiteDriver{}
}

// tryWriting fails if the server can't write to all files of the database. In
// that case, SQLite silently opens the database only for reading. The database
// stays unchanged.
func tryWriting(ctx *sql.DB) error {
	tx, err := ctx.Begin()
	if err != nil {
		return err
	}
	_, err = tx.Exec("CREATE TABLE write_test (id INTEGER)")
	return errors.Join(err, tx.Rollback())
}

// isAccessError reports whether the server's user lacks access to a file.
func isAccessError(err error) bool {
	if sqliteErr, ok := errors.AsType[sqlite3.Error](err); ok {
		switch sqliteErr.Code {
		case sqlite3.ErrCantOpen, sqlite3.ErrPerm, sqlite3.ErrReadonly:
			return true
		}
	}
	return errors.Is(err, fs.ErrPermission)
}

// explainAccessError returns the error's message. If the reason is missing
// access, it adds which user needs access to the given files.
func explainAccessError(err error, files string) string {
	if !isAccessError(err) {
		return err.Error()
	}
	return fmt.Sprintf("%v. User ID %d needs write access to %s", err, os.Getuid(), files)
}
