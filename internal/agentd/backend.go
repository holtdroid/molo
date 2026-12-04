package agentd

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	clipText      = 8 << 10
	clipArgs      = 8 << 10
	maxPrompt     = 100 << 10
	statusTimeout = 15 * time.Second
)

// cli is one vendor CLI: how to run a task, parse its output, check and
// change its sign-in, and install it.
type cli interface {
	name() string
	experimental() bool
	taskCmd(req TaskRequest, dir string) (cmdSpec, error)
	parser(req TaskRequest) lineParser
	status(ctx context.Context, run runFunc, b *Backend)
	loginCmd(bin string) []string
	loginLine(line string, l *SignIn) (ready bool)
	logoutArgs() []string
	installScript() string
}

type cmdSpec struct {
	args  []string
	env   []string
	stdin string
}

// lineParser turns a CLI's stdout lines into events and, at the end, a
// result. It is a pure state machine; the runner assigns Seq and At.
type lineParser interface {
	feed(line []byte) []Event
	stderr(line string) (stop bool)
	done() bool
	finish() *Result
}

type runFunc func(ctx context.Context, args ...string) (out string, exitCode int, err error)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string { return ansi.ReplaceAllString(s, "") }

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s + "…"
}

func scrubArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		b, _ := json.Marshal(clip(string(raw), clipArgs))
		return b
	}
	b, _ := json.Marshal(scrub(v))
	if len(b) > clipArgs {
		b, _ = json.Marshal(clip(string(b), clipArgs))
	}
	return b
}

func scrub(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = scrub(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = scrub(e)
		}
		return x
	case string:
		if looksBinary(x) {
			return "[image]"
		}
	}
	return v
}

var base64Chars = regexp.MustCompile(`^[A-Za-z0-9+/=_\-\s]+$`)

func looksBinary(s string) bool {
	if strings.HasPrefix(s, "data:image/") || strings.HasPrefix(s, "data:application/octet-stream") {
		return true
	}
	return len(s) >= 1024 && !strings.Contains(s, " ") && base64Chars.MatchString(s)
}

// contentText flattens MCP or Anthropic content blocks into text; images
// become a placeholder.
func contentText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if looksBinary(x) {
			return "[image]"
		}
		return x
	case []any:
		var parts []string
		for _, e := range x {
			if t := contentText(e); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		switch x["type"] {
		case "image", "audio":
			return "[" + x["type"].(string) + "]"
		case "text":
			s, _ := x["text"].(string)
			return s
		}
		if c, ok := x["content"]; ok {
			return contentText(c)
		}
		if s, ok := x["text"].(string); ok {
			return s
		}
		b, _ := json.Marshal(scrub(x))
		return string(b)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

func structuredFrom(answer string, schema json.RawMessage) json.RawMessage {
	if len(schema) == 0 {
		return nil
	}
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	return nil
}

func rawOrNil(r json.RawMessage) json.RawMessage {
	if len(r) == 0 || string(r) == "null" {
		return nil
	}
	return r
}

var urlRe = regexp.MustCompile(`https://\S+`)

func findURL(line string) string { return urlRe.FindString(stripANSI(line)) }
