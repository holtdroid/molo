package vars

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
)

// MinSecretLen is the shortest secret value: anything shorter would mask
// ordinary text all over trees and logs.
const MinSecretLen = 4

const Masked = "***"

type Masker struct {
	patterns []string
	index    map[string][]string
}

func NewMasker(values []string) *Masker {
	seen := map[string]bool{}
	m := &Masker{index: map[string][]string{}}
	for _, v := range values {
		if len(v) < MinSecretLen {
			continue
		}
		b := []byte(v)
		for _, form := range []string{
			v,
			base64.StdEncoding.EncodeToString(b),
			base64.RawStdEncoding.EncodeToString(b),
			base64.URLEncoding.EncodeToString(b),
			base64.RawURLEncoding.EncodeToString(b),
			hex.EncodeToString(b),
			strings.ToUpper(hex.EncodeToString(b)),
			url.QueryEscape(v),
			url.PathEscape(v),
			jsonEscape(v, true),
			jsonEscape(v, false),
		} {
			if !seen[form] {
				seen[form] = true
				m.patterns = append(m.patterns, form)
				m.index[form[:MinSecretLen]] = append(m.index[form[:MinSecretLen]], form)
			}
		}
	}
	return m
}

func jsonEscape(v string, html bool) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(html)
	_ = enc.Encode(v)
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(buf.String(), "\n"), `"`), `"`)
}

func (m *Masker) Empty() bool { return m == nil || len(m.patterns) == 0 }

// Mask replaces every occurrence of a secret, raw or encoded, with ***;
// overlapping and adjacent occurrences collapse into one.
func (m *Masker) Mask(s string) string {
	if m.Empty() || s == "" {
		return s
	}
	var spans [][2]int
	for i := 0; i+MinSecretLen <= len(s); i++ {
		for _, p := range m.index[s[i:i+MinSecretLen]] {
			if strings.HasPrefix(s[i:], p) {
				spans = append(spans, [2]int{i, i + len(p)})
			}
		}
	}
	if len(spans) == 0 {
		return s
	}
	var out strings.Builder
	pos := 0
	for k := 0; k < len(spans); {
		start, end := spans[k][0], spans[k][1]
		for k++; k < len(spans) && spans[k][0] <= end; k++ {
			end = max(end, spans[k][1])
		}
		out.WriteString(s[pos:start])
		out.WriteString(Masked)
		pos = end
	}
	out.WriteString(s[pos:])
	return out.String()
}
