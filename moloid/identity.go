package moloid

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
)

const (
	HRP        = "molo"
	KeySalt    = "molo"
	KeyLabel   = "molo-id/ed25519/v1"
	IDLength   = len(HRP) + 1 + 52 + checksumChars
	ShortChars = 4
)

var ErrInvalidID = errors.New("moloid: not a molo1… ID")

type Identity struct {
	mnemonic string
	key      ed25519.PrivateKey
	id       string
}

// FromMnemonic checks the phrase and derives its key.
func FromMnemonic(phrase string) (*Identity, error) {
	m, err := ParseMnemonic(phrase)
	if err != nil {
		return nil, err
	}
	seed, err := Seed(m, "")
	if err != nil {
		return nil, err
	}
	keySeed, err := hkdf.Key(sha256.New, seed, []byte(KeySalt), KeyLabel, ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	key := ed25519.NewKeyFromSeed(keySeed)
	id, err := EncodeID(key.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}
	return &Identity{mnemonic: m, key: key, id: id}, nil
}

func Generate(r io.Reader) (*Identity, error) {
	m, err := NewMnemonic(r)
	if err != nil {
		return nil, err
	}
	return FromMnemonic(m)
}

func (i *Identity) ID() string                   { return i.id }
func (i *Identity) Mnemonic() string             { return i.mnemonic }
func (i *Identity) PublicKey() ed25519.PublicKey { return i.key.Public().(ed25519.PublicKey) }
func (i *Identity) Sign(msg []byte) []byte       { return ed25519.Sign(i.key, msg) }

func EncodeID(pub ed25519.PublicKey) (string, error) {
	if len(pub) != ed25519.PublicKeySize {
		return "", ErrInvalidID
	}
	return EncodeBech32m(HRP, pub)
}

func ParseID(id string) (ed25519.PublicKey, error) {
	hrp, data, err := DecodeBech32mBytes(id)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if hrp != HRP || len(data) != ed25519.PublicKeySize {
		return nil, ErrInvalidID
	}
	return ed25519.PublicKey(data), nil
}

func Verify(id string, msg, sig []byte) bool {
	pub, err := ParseID(id)
	if err != nil {
		return false
	}
	return ed25519.Verify(pub, msg, sig)
}

// Short is the form the panel shows: molo1qx7f…k3fz.
func Short(id string) string {
	head := len(HRP) + 1 + ShortChars
	if len(id) <= head+ShortChars+1 {
		return id
	}
	return id[:head] + "…" + id[len(id)-ShortChars:]
}
