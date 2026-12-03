// Package moloid derives a Molo ID from a 12-word BIP39 phrase: the phrase's
// BIP39 seed goes through HKDF-SHA256 to an Ed25519 key, and the public key,
// bech32m-encoded with the "molo" prefix, is the ID.
package moloid

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

const (
	Words        = 12
	EntropyBytes = 16
)

//go:embed english.txt
var englishTxt string

var (
	wordlist  = strings.Fields(englishTxt)
	wordIndex = func() map[string]int {
		m := make(map[string]int, len(wordlist))
		for i, w := range wordlist {
			m[w] = i
		}
		return m
	}()
)

var (
	ErrWordCount = fmt.Errorf("moloid: a recovery phrase has %d words", Words)
	ErrChecksum  = errors.New("moloid: the recovery phrase's checksum doesn't match, check for a typo")
)

type UnknownWordError struct {
	Position int
}

func (e *UnknownWordError) Error() string {
	return fmt.Sprintf("moloid: word %d is not in the BIP39 English wordlist", e.Position)
}

func NewMnemonic(r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	entropy := make([]byte, EntropyBytes)
	if _, err := io.ReadFull(r, entropy); err != nil {
		return "", fmt.Errorf("moloid: entropy: %w", err)
	}
	return MnemonicFromEntropy(entropy)
}

func MnemonicFromEntropy(entropy []byte) (string, error) {
	if len(entropy) != EntropyBytes {
		return "", fmt.Errorf("moloid: entropy must be %d bytes", EntropyBytes)
	}
	sum := sha256.Sum256(entropy)
	bits := append(append([]byte{}, entropy...), sum[0])
	words := make([]string, Words)
	for i := range words {
		words[i] = wordlist[readBits(bits, i*11, 11)]
	}
	return strings.Join(words, " "), nil
}

// ParseMnemonic checks a phrase and returns it normalized: lower case, single
// spaces.
func ParseMnemonic(phrase string) (string, error) {
	fields := strings.FieldsFunc(strings.ToLower(phrase), unicode.IsSpace)
	if len(fields) != Words {
		return "", ErrWordCount
	}
	bits := make([]byte, EntropyBytes+1)
	for i, w := range fields {
		idx, ok := wordIndex[w]
		if !ok {
			return "", &UnknownWordError{Position: i + 1}
		}
		writeBits(bits, i*11, 11, idx)
	}
	sum := sha256.Sum256(bits[:EntropyBytes])
	if sum[0]&0xf0 != bits[EntropyBytes]&0xf0 {
		return "", ErrChecksum
	}
	return strings.Join(fields, " "), nil
}

// Seed is the BIP39 seed of a checked phrase.
func Seed(mnemonic, passphrase string) ([]byte, error) {
	return pbkdf2.Key(sha512.New, mnemonic, []byte("mnemonic"+passphrase), 2048, 64)
}

func readBits(b []byte, off, n int) int {
	v := 0
	for i := range n {
		bit := off + i
		v = v<<1 | int(b[bit/8]>>(7-bit%8)&1)
	}
	return v
}

func writeBits(b []byte, off, n, v int) {
	for i := range n {
		bit := off + i
		if v>>(n-1-i)&1 == 1 {
			b[bit/8] |= 1 << (7 - bit%8)
		}
	}
}
