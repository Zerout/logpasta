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
}

// Options controls how the database is opened.
type Options struct {
	// ExternalCheckpoints means another process (Litestream) checkpoints the
	// write-ahead log, so SQLite's automatic checkpoints are turned off, as
	// Litestream recommends. Without such a process, the write-ahead log would
	// grow forever, so leave this off when Litestream isn't running.
	ExternalCheckpoints bool
}

func New(path string) store.Store {
	return NewWithOptions(path, Options{})
}

func NewWithOptions(path string, opts Options) store.Store {
	ensureDirExists(filepath.Dir(path))

	// Apply Litestream recommendations: https://litestream.io/tips/
	connectionPragmas := `
PRAGMA busy_timeout = 5000;
PRAGMA synchronous = NORMAL;`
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

	applyMigrations(ctx)

	return &db{
		ctx: ctx,
	}
}

func (d db) GetEntry(id string) (string, error) {
	var contents string
	if err := d.ctx.QueryRow("SELECT contents FROM entries WHERE id=?", id).Scan(&contents); err != nil {
		if err == sql.ErrNoRows {
			return "", store.EntryNotFoundError{ID: id}
		}
		return "", err
	}
	return contents, nil
}

func (d db) InsertEntry(id string, contents string) error {
	_, err := d.ctx.Exec(`
	INSERT INTO entries(
		id,
		creation_time,
		contents)
	values(?,?,?)`, id, time.Now().Format(time.RFC3339), contents)
	return err
}

func (d db) Close() error {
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
