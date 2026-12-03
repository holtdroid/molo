package vars

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 defaults to HMAC-SHA1
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TOTP is a parsed RFC 6238 generator: a base32 seed or an otpauth://totp URI.
type TOTP struct {
	Key       []byte
	Digits    int
	Period    int
	Algorithm string
}

func ParseTOTP(s string) (TOTP, error) {
	t := TOTP{Digits: 6, Period: 30, Algorithm: "SHA1"}
	seed := strings.TrimSpace(s)
	if strings.HasPrefix(strings.ToLower(seed), "otpauth://") {
		u, err := url.Parse(seed)
		if err != nil || !strings.EqualFold(u.Host, "totp") {
			return t, fmt.Errorf("%w: a TOTP is a base32 seed or an otpauth://totp/… URI", ErrInvalid)
		}
		q := u.Query()
		seed = q.Get("secret")
		if v := q.Get("digits"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 6 || n > 8 {
				return t, fmt.Errorf("%w: TOTP digits are 6 to 8", ErrInvalid)
			}
			t.Digits = n
		}
		if v := q.Get("period"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 300 {
				return t, fmt.Errorf("%w: a TOTP period is 1 to 300 seconds", ErrInvalid)
			}
			t.Period = n
		}
		if v := q.Get("algorithm"); v != "" {
			t.Algorithm = strings.ToUpper(v)
		}
	}
	if hashFor(t.Algorithm) == nil {
		return t, fmt.Errorf("%w: TOTP algorithm is SHA1, SHA256 or SHA512", ErrInvalid)
	}
	seed = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(seed))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(seed)
	if err != nil || len(key) < 10 {
		return t, fmt.Errorf("%w: the TOTP seed is not base32 of at least 16 characters", ErrInvalid)
	}
	t.Key = key
	return t, nil
}

func hashFor(alg string) func() hash.Hash {
	switch alg {
	case "SHA1":
		return sha1.New
	case "SHA256":
		return sha256.New
	case "SHA512":
		return sha512.New
	}
	return nil
}

// Code is the one-time code at t.
func (t TOTP) Code(at time.Time) string {
	mac := hmac.New(hashFor(t.Algorithm), t.Key)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/int64(t.Period)))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range t.Digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", t.Digits, bin%mod)
}

// ValidUntil is when the code at t stops being valid.
func (t TOTP) ValidUntil(at time.Time) time.Time {
	p := int64(t.Period)
	return time.Unix((at.Unix()/p+1)*p, 0).UTC()
}
