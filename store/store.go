package store

import "fmt"

type Store interface {
	// ReadEntry reads up to length bytes of an entry's contents, starting at
	// offset. It also returns the size of the whole contents in bytes.
	ReadEntry(id string, offset, length int64) (piece []byte, size int64, err error)
	InsertEntry(id string, contents string) error
	Close() error
}

// EntryNotFoundError occurs when no entry exists with the given ID.
type EntryNotFoundError struct {
	ID string
}

func (f EntryNotFoundError) Error() string {
	return fmt.Sprintf("could not find entry with ID=%v", f.ID)
}
