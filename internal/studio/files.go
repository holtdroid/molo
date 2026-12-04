package studio

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxDocBytes = 64 << 10

var docRe = regexp.MustCompile(`^(widgets|wallet)/[a-z0-9][a-z0-9-]{0,62}\.json$|^icons/[a-z0-9][a-z0-9-]{0,62}\.svg$`)

func checkDoc(p string) error {
	if !docRe.MatchString(p) {
		return fmt.Errorf("%w: path %q: widgets/<id>.json, wallet/<id>.json or icons/<name>.svg", ErrInvalid, p)
	}
	return nil
}

// WriteFile commits one widget, wallet card or icon; nil data deletes it.
// It reports the commit and whether anything changed.
func (s *Studio) WriteFile(p string, data []byte, author, note string) (string, bool, error) {
	if err := checkDoc(p); err != nil {
		return "", false, err
	}
	if len(data) > maxDocBytes {
		return "", false, fmt.Errorf("%w: %s has %d bytes, more than %d", ErrInvalid, p, len(data), maxDocBytes)
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxNote {
		return "", false, fmt.Errorf("%w: note has more than %d characters", ErrInvalid, maxNote)
	}
	if note == "" {
		note = "save " + p
		if data == nil {
			note = "delete " + p
		}
	}
	author = cmp.Or(strings.Join(strings.Fields(authorRe.ReplaceAllString(author, " ")), " "), "owner")
	s.mu.Lock()
	defer s.mu.Unlock()
	if data == nil {
		if _, err := s.readLocked(p); err != nil {
			return "", false, err
		}
	}
	h, changed, err := s.repo.put(map[string][]byte{p: data}, author, note, s.now())
	if err != nil {
		return "", false, err
	}
	return h.String(), changed, nil
}

// ReadFile is a widget, wallet card or icon at HEAD.
func (s *Studio) ReadFile(p string) ([]byte, error) {
	if err := checkDoc(p); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked(p)
}

func (s *Studio) readLocked(p string) ([]byte, error) {
	c, err := s.repo.resolve("")
	if err != nil {
		return nil, err
	}
	hashes, err := s.repo.files(c, path.Dir(p))
	if err != nil {
		return nil, err
	}
	h, ok := hashes[path.Base(p)]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
	}
	return s.repo.read(h)
}

// ReadDir is every file of widgets/, wallet/ or icons/ at HEAD, name → data.
func (s *Studio) ReadDir(dir string) (map[string][]byte, error) {
	if dir != "widgets" && dir != "wallet" && dir != "icons" {
		return nil, fmt.Errorf("%w: folder %q", ErrInvalid, dir)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]byte{}
	c, err := s.repo.resolve("")
	if errors.Is(err, ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	hashes, err := s.repo.files(c, dir)
	if err != nil {
		return nil, err
	}
	for name, h := range hashes {
		if strings.Contains(name, "/") {
			continue
		}
		data, err := s.repo.read(h)
		if err != nil {
			return nil, err
		}
		out[name] = data
	}
	return out, nil
}
