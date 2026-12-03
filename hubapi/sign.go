package hubapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/holtdroid/molo/moloid"
)

const (
	HeaderID            = "Molo-Id"
	HeaderSentAt        = "Molo-Sent-At"
	HeaderSignature     = "Molo-Signature"
	HeaderSignatureFrom = "Molo-Signature-From"
	HeaderSignatureInto = "Molo-Signature-Into"

	SignatureScheme = "ed25519="
	SignaturePrefix = "molo-hub-v1"
	Window          = 10 * time.Minute
)

var (
	ErrUnsigned  = errors.New("hubapi: request is not signed")
	ErrSignature = errors.New("hubapi: bad signature")
	ErrClock     = errors.New("hubapi: Molo-Sent-At is outside the allowed window")
)

// RequestTarget is the signed path: the escaped path plus the query, if any.
func RequestTarget(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return r.URL.EscapedPath()
	}
	return r.URL.EscapedPath() + "?" + r.URL.RawQuery
}

// StringToSign is "molo-hub-v1\nMETHOD\npath\nsentAt\nhex(sha256(body))".
func StringToSign(method, target, sentAt string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{SignaturePrefix, strings.ToUpper(method), target, sentAt, hex.EncodeToString(sum[:])}, "\n"))
}

func FormatSentAt(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

func encodeSignature(sig []byte) string {
	return SignatureScheme + base64.RawURLEncoding.EncodeToString(sig)
}

func decodeSignature(v string) ([]byte, error) {
	raw, ok := strings.CutPrefix(v, SignatureScheme)
	if !ok {
		return nil, ErrSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, ErrSignature
	}
	return sig, nil
}

// Sign sets Molo-Id, Molo-Sent-At and Molo-Signature; body must be the exact
// bytes sent.
func Sign(r *http.Request, id *moloid.Identity, body []byte, now time.Time) {
	sentAt := FormatSentAt(now)
	r.Header.Set(HeaderID, id.ID())
	r.Header.Set(HeaderSentAt, sentAt)
	r.Header.Set(HeaderSignature, encodeSignature(id.Sign(StringToSign(r.Method, RequestTarget(r), sentAt, body))))
}

// SignMerge signs a merge request with both keys; Molo-Id names the source.
func SignMerge(r *http.Request, from, into *moloid.Identity, body []byte, now time.Time) {
	sentAt := FormatSentAt(now)
	msg := StringToSign(r.Method, RequestTarget(r), sentAt, body)
	r.Header.Set(HeaderID, from.ID())
	r.Header.Set(HeaderSentAt, sentAt)
	r.Header.Set(HeaderSignatureFrom, encodeSignature(from.Sign(msg)))
	r.Header.Set(HeaderSignatureInto, encodeSignature(into.Sign(msg)))
}

func checkedMessage(r *http.Request, body []byte, now time.Time) ([]byte, error) {
	sentAt := r.Header.Get(HeaderSentAt)
	if sentAt == "" {
		return nil, ErrUnsigned
	}
	t, err := time.Parse(time.RFC3339, sentAt)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrClock, err)
	}
	if d := now.Sub(t); d > Window || d < -Window {
		return nil, ErrClock
	}
	return StringToSign(r.Method, RequestTarget(r), sentAt, body), nil
}

func verifyHeader(r *http.Request, header, id string, msg []byte) error {
	v := r.Header.Get(header)
	if v == "" {
		return ErrUnsigned
	}
	sig, err := decodeSignature(v)
	if err != nil {
		return err
	}
	if !moloid.Verify(id, msg, sig) {
		return ErrSignature
	}
	return nil
}

// Verify checks a request signed by Sign and returns its Molo ID.
func Verify(r *http.Request, body []byte, now time.Time) (string, error) {
	id := r.Header.Get(HeaderID)
	if id == "" {
		return "", ErrUnsigned
	}
	msg, err := checkedMessage(r, body, now)
	if err != nil {
		return "", err
	}
	if err := verifyHeader(r, HeaderSignature, id, msg); err != nil {
		return "", err
	}
	return id, nil
}

// VerifyMerge checks both signatures of a merge request against the IDs in
// its body.
func VerifyMerge(r *http.Request, body []byte, m Merge, now time.Time) error {
	if m.V != Version || m.From == "" || m.Into == "" || m.From == m.Into || m.Nonce == "" {
		return errors.New("hubapi: invalid merge document")
	}
	if r.Header.Get(HeaderID) != m.From {
		return ErrSignature
	}
	msg, err := checkedMessage(r, body, now)
	if err != nil {
		return err
	}
	if err := verifyHeader(r, HeaderSignatureFrom, m.From, msg); err != nil {
		return err
	}
	return verifyHeader(r, HeaderSignatureInto, m.Into, msg)
}
