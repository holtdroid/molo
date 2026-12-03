//go:build !linux

package doctor

import "errors"

func mountBinder() error { return errors.ErrUnsupported }

func freeDisk(string) (uint64, error) { return 0, errors.ErrUnsupported }
