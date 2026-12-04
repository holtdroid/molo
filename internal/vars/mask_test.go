package vars

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	const secret = "p@ss word/1"
	tests := []struct {
		name    string
		secrets []string
		in      string
		want    string
	}{
		{"no secrets", nil, "hello", "hello"},
		{"empty text", []string{secret}, "", ""},
		{"exact", []string{secret}, "pw=" + secret + ";", "pw=***;"},
		{"twice", []string{secret}, secret + " and " + secret, "*** and ***"},
		{"adjacent", []string{secret}, secret + secret, "***"},
		{"base64", []string{secret}, "b=" + base64.StdEncoding.EncodeToString([]byte(secret)), "b=***"},
		{"base64 url raw", []string{secret}, base64.RawURLEncoding.EncodeToString([]byte(secret)), "***"},
		{"hex", []string{secret}, hex.EncodeToString([]byte(secret)), "***"},
		{"hex upper", []string{secret}, strings.ToUpper(hex.EncodeToString([]byte(secret))), "***"},
		{"query escaped", []string{secret}, "?q=" + url.QueryEscape(secret), "?q=***"},
		{"path escaped", []string{secret}, "/x/" + url.PathEscape(secret), "/x/***"},
		{"short secret ignored", []string{"abc"}, "abcabc", "abcabc"},
		{"min length", []string{"abcd"}, "xabcdx", "x***x"},
		{"overlapping secrets", []string{"abcdef", "defghi"}, "abcdefghi!", "***!"},
		{"contained secret", []string{"secret-long", "long"}, "a secret-long b long", "a *** b ***"},
		{"self overlap", []string{"aaaa"}, "aaaaaa", "***"},
		{"unicode", []string{"пароль"}, "мой пароль тут", "мой *** тут"},
		{"no match", []string{secret}, "nothing here", "nothing here"},
		{"json escaped", []string{`a"b\c<d>&`}, `{"v":"a\"b\\c\u003cd\u003e\u0026"}`, `{"v":"***"}`},
		{"json escaped without html", []string{`a"b<d>`}, `{"v":"a\"b<d>"}`, `{"v":"***"}`},
	}
	for _, tt := range tests {
		if got := NewMasker(tt.secrets).Mask(tt.in); got != tt.want {
			t.Errorf("%s: Mask(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
	many := make([]string, 0, 5000)
	for i := range 5000 {
		many = append(many, fmt.Sprintf("imported-pass-%04d", i))
	}
	big := strings.Repeat("ordinary tree text ", 5000) + many[4321] + strings.Repeat(" tail", 1000)
	if got := NewMasker(many).Mask(big); strings.Contains(got, many[4321]) || !strings.Contains(got, "text *** tail") {
		t.Fatal("many secrets: the value was not masked")
	}
	var m *Masker
	if m.Mask("x") != "x" || !m.Empty() {
		t.Fatal("nil masker")
	}
}
