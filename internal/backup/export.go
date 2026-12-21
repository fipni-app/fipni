package backup

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// Exported says what an export wrote.
type Exported struct {
	Pages   int
	Skipped []string // pages whose saved copy is damaged
}

// Export writes a readable copy of the pages in use, as Markdown files in their
// folders: no history, trash or database. It is for reading or moving your
// knowledge; use a backup to restore Fipni. dest is a zip file if it ends in
// ".zip", and otherwise a folder. Nothing that exists is written over.
func Export(s *store.Store, dataDir, dest string, now time.Time) (Exported, error) {
	var out Exported
	if inside, err := Inside(dest, dataDir); err != nil {
		return out, err
	} else if inside {
		return out, i18n.Err("err_export_inside")
	}
	write := func(add func(name string, content io.Reader) error) error {
		skipped, pages, err := s.Export(func(name string, data []byte) error {
			return add(name, bytes.NewReader(data))
		})
		out.Pages, out.Skipped = pages, skipped
		return err
	}

	if !strings.EqualFold(filepath.Ext(dest), ".zip") {
		return out, stage(dest, "exporting", func(temp string) error {
			root, err := os.OpenRoot(temp)
			if err != nil {
				return err
			}
			defer root.Close()
			return write(func(name string, content io.Reader) error { return writeInto(root, name, content) })
		})
	}

	exists := i18n.Err("err_pair", ErrNotEmpty, dest)
	if _, err := os.Lstat(dest); err == nil {
		return out, exists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return out, err
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), "fipni-export-*"+partialSuffix)
	if err != nil {
		return out, err
	}
	defer func() {
		temp.Close()
		os.Remove(temp.Name())
	}()
	archive := zip.NewWriter(temp)
	err = write(func(name string, content io.Reader) error {
		w, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, content)
		return err
	})
	if err != nil {
		return out, err
	}
	if err := errors.Join(archive.Close(), temp.Sync(), temp.Close()); err != nil {
		return out, err
	}
	if err := os.Rename(temp.Name(), dest); err != nil {
		return out, err
	}
	return out, syncPath(filepath.Dir(dest))
}
