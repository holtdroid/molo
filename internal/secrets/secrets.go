// Package secrets resolves env: and file: references until holtdroid's
// public secrets package exists.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

var schemes = []string{"env:", "file:", "openbao:"}

var ErrUnsupported = errors.New("secrets: openbao references are not supported yet")

func IsRef(v string) bool {
	for _, s := range schemes {
		if strings.HasPrefix(v, s) {
			return true
		}
	}
	return false
}

// Resolve returns a reference's value, or v itself when it is not a
// reference. Errors never carry the value.
func Resolve(v string) (string, error) {
	switch {
	case strings.HasPrefix(v, "env:"):
		name := strings.TrimPrefix(v, "env:")
		val, ok := os.LookupEnv(name)
		if !ok || val == "" {
			return "", fmt.Errorf("secrets: environment variable %s is not set", name)
		}
		return val, nil
	case strings.HasPrefix(v, "file:"):
		path := strings.TrimPrefix(v, "file:")
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("secrets: read %s: %w", path, errors.Unwrap(err))
		}
		val := strings.TrimSpace(string(raw))
		if val == "" {
			return "", fmt.Errorf("secrets: %s is empty", path)
		}
		return val, nil
	case strings.HasPrefix(v, "openbao:"):
		return "", ErrUnsupported
	}
	return v, nil
}
