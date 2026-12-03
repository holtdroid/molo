package apps

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/holtdroid/holtdroid/apk"
)

const uploadPattern = "upload-*.apk"

var ErrTooLarge = errors.New("the build is too large")

// Uploads keeps uploaded builds in one directory until they are installed.
type Uploads struct {
	dir string
	max int64
}

// Upload is a stored build and what its manifest says.
type Upload struct {
	Path string
	Size int64
	Meta apk.Metadata
	Icon []byte
}

// NewUploads accepts builds of up to max bytes into dir and removes the
// ones a previous run left there.
func NewUploads(dir string, max int64) (*Uploads, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	left, err := filepath.Glob(filepath.Join(dir, uploadPattern))
	if err != nil {
		return nil, err
	}
	for _, p := range left {
		if err := os.Remove(p); err != nil {
			return nil, fmt.Errorf("remove a leftover upload: %w", err)
		}
	}
	return &Uploads{dir: filepath.Clean(dir), max: max}, nil
}

func (u *Uploads) Max() int64 { return u.max }

// Save stores r and parses it; the caller removes the upload.
func (u *Uploads) Save(r io.Reader) (Upload, error) {
	f, err := os.CreateTemp(u.dir, uploadPattern)
	if err != nil {
		return Upload{}, err
	}
	up := Upload{Path: f.Name()}
	n, err := io.Copy(f, io.LimitReader(r, u.max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	up.Size = n
	if err == nil && n > u.max {
		err = fmt.Errorf("%w: the limit is %d MiB", ErrTooLarge, u.max>>20)
	}
	if err == nil && n == 0 {
		err = fmt.Errorf("%w: the upload is empty", ErrInvalid)
	}
	if err == nil {
		var perr error
		up.Meta, up.Icon, perr = apk.Parse(up.Path)
		if perr != nil {
			err = fmt.Errorf("%w: the file isn't an app build", ErrInvalid)
		} else if verr := Valid(up.Meta.Package); verr != nil {
			err = verr
		}
	}
	if err != nil {
		u.Remove(up)
		return Upload{}, err
	}
	return up, nil
}

func (u *Uploads) Remove(up Upload) {
	if up.Path != "" && filepath.Dir(up.Path) == u.dir {
		_ = os.Remove(up.Path)
	}
}
