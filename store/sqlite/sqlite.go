package sqlite

import (
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/mtlynch/logpaste/store"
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
			panic(err)
		}
	}
}
