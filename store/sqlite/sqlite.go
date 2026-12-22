package sqlite

import (
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/Zerout/logpasta/store"
)

type db struct {
	ctx *sql.DB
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
}

func New(path string) store.Store {
	return NewWithOptions(path, Options{})
}

func NewWithOptions(path string, opts Options) store.Store {
	ensureDirExists(filepath.Dir(path))
	ctx, err := sql.Open("sqlite3", path)
	if err != nil {
		log.Fatalln(err)
	}

	pragmas := `
-- Apply Litestream recommendations: https://litestream.io/tips/
PRAGMA busy_timeout = 5000;
PRAGMA synchronous = NORMAL;
PRAGMA journal_mode = WAL;`
	if opts.ExternalCheckpoints {
		pragmas += `
PRAGMA wal_autocheckpoint = 0;`
	}
	if _, err := ctx.Exec(pragmas); err != nil {
		log.Fatalf("failed to set pragmas: %v", err)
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

	return &db{
		ctx: ctx,
	}
}

func (d db) ReadEntry(id string, offset, length int64) (piece []byte, size int64, err error) {
	// For text, substr counts characters. For a blob, it counts bytes, and it
	// doesn't stop at a zero byte. SQLite counts from 1.
	if err := d.ctx.QueryRow(`
	SELECT
		octet_length(contents),
		substr(CAST(contents AS BLOB), ?, ?)
	FROM
		entries
	WHERE
		id = ?`, offset+1, length, id).Scan(&size, &piece); err != nil {
		if err == sql.ErrNoRows {
			return nil, 0, store.EntryNotFoundError{ID: id}
		}
		return nil, 0, err
	}
	return piece, size, nil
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
			panic(err)
		}
	}
}
