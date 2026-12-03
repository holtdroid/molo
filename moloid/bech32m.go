package moloid

import (
	"errors"
	"fmt"
	"strings"
)

const (
	charset       = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	bech32mConst  = 0x2bc830a3
	maxBech32Len  = 90
	checksumChars = 6
)

var ErrBech32 = errors.New("moloid: invalid bech32m string")

func polymod(values []byte) uint32 {
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ uint32(v)
		for i := range 5 {
			if top>>i&1 == 1 {
				chk ^= gen[i]
			}
		}
	}
	return chk
}

func hrpExpand(hrp string) []byte {
	out := make([]byte, 0, len(hrp)*2+1)
	for i := range len(hrp) {
		out = append(out, hrp[i]>>5)
	}
	out = append(out, 0)
	for i := range len(hrp) {
		out = append(out, hrp[i]&31)
	}
	return out
}

func EncodeBech32m(hrp string, data []byte) (string, error) {
	five, err := convertBits(data, 8, 5, true)
	if err != nil {
		return "", err
	}
	return encode5(strings.ToLower(hrp), five)
}

func encode5(hrp string, five []byte) (string, error) {
	if len(hrp)+1+len(five)+checksumChars > maxBech32Len || hrp == "" {
		return "", ErrBech32
	}
	values := append(hrpExpand(hrp), five...)
	mod := polymod(append(values, make([]byte, checksumChars)...)) ^ bech32mConst
	var b strings.Builder
	b.WriteString(hrp)
	b.WriteByte('1')
	for _, v := range five {
		b.WriteByte(charset[v])
	}
	for i := range checksumChars {
		b.WriteByte(charset[mod>>(5*(5-i))&31])
	}
	return b.String(), nil
}

// DecodeBech32m returns the human-readable part and the 5-bit groups.
func DecodeBech32m(s string) (string, []byte, error) {
	if len(s) > maxBech32Len {
		return "", nil, ErrBech32
	}
	lower, upper := strings.ToLower(s), strings.ToUpper(s)
	if s != lower && s != upper {
		return "", nil, fmt.Errorf("%w: mixed case", ErrBech32)
	}
	s = lower
	for i := range len(s) {
		if s[i] < 33 || s[i] > 126 {
			return "", nil, fmt.Errorf("%w: character out of range", ErrBech32)
		}
	}
	sep := strings.LastIndexByte(s, '1')
	if sep < 1 || sep+checksumChars+1 > len(s) {
		return "", nil, fmt.Errorf("%w: separator", ErrBech32)
	}
	hrp := s[:sep]
	data := make([]byte, 0, len(s)-sep-1)
	for i := sep + 1; i < len(s); i++ {
		v := strings.IndexByte(charset, s[i])
		if v < 0 {
			return "", nil, fmt.Errorf("%w: character %q", ErrBech32, s[i])
		}
		data = append(data, byte(v))
	}
	if polymod(append(hrpExpand(hrp), data...)) != bech32mConst {
		return "", nil, fmt.Errorf("%w: checksum", ErrBech32)
	}
	return hrp, data[:len(data)-checksumChars], nil
}

func DecodeBech32mBytes(s string) (string, []byte, error) {
	hrp, five, err := DecodeBech32m(s)
	if err != nil {
		return "", nil, err
	}
	data, err := convertBits(five, 5, 8, false)
	if err != nil {
		return "", nil, err
	}
	return hrp, data, nil
}

func convertBits(data []byte, from, to uint, pad bool) ([]byte, error) {
	var acc, bits uint
	maxv := uint(1)<<to - 1
	out := make([]byte, 0, len(data)*int(from)/int(to)+1)
	for _, v := range data {
		if uint(v)>>from != 0 {
			return nil, ErrBech32
		}
		acc = acc<<from | uint(v)
		bits += from
		for bits >= to {
			bits -= to
			out = append(out, byte(acc>>bits&maxv))
		}
	}
	if pad {
		if bits > 0 {
			out = append(out, byte(acc<<(to-bits)&maxv))
		}
	} else if bits >= from || acc<<(to-bits)&maxv != 0 {
		return nil, fmt.Errorf("%w: padding", ErrBech32)
	}
	return out, nil
}
