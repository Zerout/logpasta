package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"strings"
)

// maxUploadMemory is how much of an upload stays in memory while the client
// sends it. Most pastes are smaller.
const maxUploadMemory = 64 * 1024

// maxFormParts limits the work that a form with many tiny parts can cause. It is
// the same limit that Go's own form parser has.
const maxFormParts = 1000

var (
	errTemporaryFile = errors.New("can't use temporary file")
	errNoPasteInForm = errors.New("form contains neither a value nor a file")
)

// upload receives a paste from a client. A slow client can take minutes to send
// a large paste, so everything that exceeds maxUploadMemory goes to a temporary
// file. Otherwise, a few hundred slow uploads could use up all memory.
type upload struct {
	folder string
	size   int64
	memory bytes.Buffer
	file   *os.File
}

func (u *upload) Write(p []byte) (int, error) {
	if u.file == nil && u.memory.Len()+len(p) > maxUploadMemory {
		if err := u.moveToFile(); err != nil {
			return 0, fmt.Errorf("%w: %w", errTemporaryFile, err)
		}
	}
	if u.file == nil {
		n, err := u.memory.Write(p)
		u.size += int64(n)
		return n, err
	}
	n, err := u.file.Write(p)
	u.size += int64(n)
	if err != nil {
		return n, fmt.Errorf("%w: %w", errTemporaryFile, err)
	}
	return n, nil
}

func (u *upload) moveToFile() error {
	file, err := os.CreateTemp(u.folder, "upload-*")
	if err != nil {
		return err
	}
	u.file = file
	// An open file stays usable without its name, and the system deletes it as
	// soon as it is closed, even if the server crashes.
	if err := os.Remove(file.Name()); err != nil {
		return err
	}
	_, err = u.memory.WriteTo(file)
	u.memory = bytes.Buffer{}
	return err
}

// contents loads the whole paste into memory.
func (u *upload) contents() (string, error) {
	if u.file == nil {
		return u.memory.String(), nil
	}
	if _, err := u.file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("%w: %w", errTemporaryFile, err)
	}
	var contents strings.Builder
	contents.Grow(int(u.size))
	if _, err := io.Copy(&contents, u.file); err != nil {
		return "", fmt.Errorf("%w: %w", errTemporaryFile, err)
	}
	return contents.String(), nil
}

// reset discards everything received so far.
func (u *upload) reset() {
	u.close()
	*u = upload{folder: u.folder}
}

// close releases the temporary file, if there is one.
func (u *upload) close() {
	if u.file == nil {
		return
	}
	if err := u.file.Close(); err != nil {
		log.Printf("failed to close temporary file: %v", err)
	}
}

// receiveForm receives the paste from a form. That is the form's first value,
// or its first file if it has no values.
func receiveForm(form *multipart.Reader, paste *upload) error {
	hasValue, hasFile := false, false
	for range maxFormParts {
		part, err := form.NextPart()
		if err == io.EOF {
			if !hasValue && !hasFile {
				return errNoPasteInForm
			}
			return nil
		}
		if err != nil {
			return err
		}

		isFile := part.FileName() != ""
		if part.FormName() == "" || hasValue || (isFile && hasFile) {
			continue
		}
		if hasFile {
			paste.reset()
		}
		if _, err := io.Copy(paste, part); err != nil {
			return err
		}
		hasValue, hasFile = !isFile, isFile
	}
	return multipart.ErrMessageTooLarge
}
