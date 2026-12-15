package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

// errExists: a new review's file appeared before it could be created.
var errExists = errors.New("a review with this slug already exists")

// fileVersion identifies a file's content. The edit form carries it, so Save can tell when
// the file changed on disk after the form was opened.
func fileVersion(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// encodeReview writes the review in the hand-written format and proves the result loads:
// it is parsed and validated again, so a file the site can't build is never written.
func encodeReview(rv content.Review) ([]byte, error) {
	data := rv.Marshal()
	back, err := content.ParseReview(data)
	if err != nil {
		return nil, fmt.Errorf("written review does not parse: %w", err)
	}
	back.Slug = rv.Slug
	if err := back.Validate(); err != nil {
		return nil, fmt.Errorf("written review is not valid: %w", err)
	}
	return data, nil
}

// writeFileAtomic writes data to path so readers only ever see the old or the new file:
// a temp file in the same folder, synced, then renamed over path. With overwrite false it is
// linked instead, which fails if path exists: two creates can't both win.
func writeFileAtomic(path string, data []byte, overwrite bool) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	// Whatever happens, the temp file does not stay behind.
	defer func() {
		if rmErr := os.Remove(tmp.Name()); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
			err = rmErr
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() // the write error is the one to report
		return err
	}
	if err := tmp.Chmod(0o644); err != nil { // like a file created by hand; CreateTemp uses 0600
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil { // on disk before it gets the real name
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if overwrite {
		return os.Rename(tmp.Name(), path)
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errExists
		}
		return err
	}
	return nil
}
