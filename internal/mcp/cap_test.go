package mcp

import (
	"strings"
	"testing"
)

func TestCapOutputMasksBeforeTruncating(t *testing.T) {
	const secret = "s3cr3t-token-value"
	s := &Server{opts: Options{Mask: func(t string) string { return strings.ReplaceAll(t, secret, "***") }}}
	text := strings.Repeat("x", maxOutputBytes-5) + secret
	got := s.capOutput(text)
	if strings.Contains(got, secret[:5]) {
		t.Fatalf("a secret prefix survived truncation: %q", got[len(got)-80:])
	}
}
