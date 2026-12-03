package owner

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinPasswordLen = 12
	MaxPasswordLen = 256
)

type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
}

var params = argonParams{memory: 64 << 10, time: 2, threads: 2}

// MaxHashing caps concurrent argon2id runs: each takes 64 MiB, and sign-in
// attempts from many addresses would otherwise exhaust a small host's memory.
const MaxHashing = 2

var (
	hashing = make(chan struct{}, MaxHashing)
	idKey   = argon2.IDKey
)

func deriveKey(p string, salt []byte, pr argonParams, n uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return idKey([]byte(p), salt, pr.time, pr.memory, pr.threads, n)
}

var (
	ErrWeakPassword = fmt.Errorf("owner: the password needs %d to %d characters", MinPasswordLen, MaxPasswordLen)
	errBadHash      = errors.New("owner: unreadable password hash")
)

func checkPassword(p string) error {
	if n := utf8.RuneCountInString(p); n < MinPasswordLen || len(p) > MaxPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

func hashPassword(p string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := deriveKey(p, salt, params, 32)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, params.memory, params.time, params.threads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func verifyPassword(hash, p string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errBadHash
	}
	var version int
	var pr argonParams
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errBadHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &pr.memory, &pr.time, &pr.threads); err != nil {
		return false, errBadHash
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil {
		return false, errBadHash
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errBadHash
	}
	got := deriveKey(p, salt, pr, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
