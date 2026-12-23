package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// maxUploadMemory is how much of an upload stays in memory while the client
// sends it. Most pastes are smaller.
const maxUploadMemory = 64 * 1024

// temporaryFilePattern is specific enough to never match someone else's file.
const temporaryFilePattern = "logpasta-upload-*.tmp"

// maxFormParts limits the work that a form with many tiny parts can cause. It is
// the same limit that Go's own form parser has.
const maxFormParts = 1000

// maxPartHeader is how much a client can send before the contents of a form's
// next part begin. Real headers have a few hundred bytes.
const maxPartHeader = 16 * 1024

var (
	errTemporaryFile     = errors.New("can't use temporary file")
	errNoPasteInForm     = errors.New("form contains neither a value nor a file")
	errPartHeaderTooLong = errors.New("form has a part with too long a header")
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
	file, err := os.CreateTemp(u.folder, temporaryFilePattern)
	if err != nil {
		return err
	}
	u.file = file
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

// close deletes the temporary file, if there is one.
func (u *upload) close() {
	if u.file == nil {
		return
	}
	if err := u.file.Close(); err != nil {
		log.Printf("failed to close temporary file: %v", err)
	}
	// While one server replaces another one, the new one may have been faster.
	if err := os.Remove(u.file.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("failed to delete temporary file: %v", err)
	}
}

// deleteLeftoverUploads deletes the temporary files of uploads that were still
// arriving when the server crashed or was killed.
func deleteLeftoverUploads(folder string) {
	files, err := filepath.Glob(filepath.Join(folder, temporaryFilePattern))
	if err != nil {
		log.Printf("failed to look for unfinished uploads: %v", err)
	}
	for _, file := range files {
		if err := os.Remove(file); err != nil {
			log.Printf("failed to delete unfinished upload: %v", err)
		}
	}
}

// formBody is the body of a request that contains a form. Go's form parser keeps
// the header of a part in memory until the client has sent all of it, so
// formBody delivers at most maxPartHeader bytes while the parser reads a header.
type formBody struct {
	io.ReadCloser
	inHeader   bool
	headerLeft int
}

func (b *formBody) Read(p []byte) (int, error) {
	if !b.inHeader {
		return b.ReadCloser.Read(p)
	}
	if b.headerLeft == 0 {
		return 0, errPartHeaderTooLong
	}
	n, err := b.ReadCloser.Read(p[:min(len(p), b.headerLeft)])
	b.headerLeft -= n
	return n, err
}

// nextPart returns the form's next part. The caller must have read the one
// before it to the end.
func (b *formBody) nextPart(form *multipart.Reader) (*multipart.Part, error) {
	b.inHeader, b.headerLeft = true, maxPartHeader
	defer func() { b.inHeader = false }()
	return form.NextPart()
}

// receiveForm receives the paste from a form. That is the form's first value,
// or its first file if it has no values.
func receiveForm(r *http.Request, paste *upload) error {
	body := &formBody{ReadCloser: r.Body}
	r.Body = body
	form, err := r.MultipartReader()
	if err != nil {
		return err
	}

	hasValue, hasFile := false, false
	for parts := 1; ; parts++ {
		part, err := body.nextPart(form)
		if err == io.EOF {
			if !hasValue && !hasFile {
				return errNoPasteInForm
			}
			return nil
		}
		if err != nil {
			return err
		}
		if parts > maxFormParts {
			return multipart.ErrMessageTooLarge
		}

		isFile := part.FileName() != ""
		if part.FormName() == "" || hasValue || (isFile && hasFile) {
			if _, err := io.Copy(io.Discard, part); err != nil {
				return err
			}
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
}
