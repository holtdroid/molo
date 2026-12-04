package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type codexCLI struct{}

func (codexCLI) name() string       { return BackendCodex }
func (codexCLI) experimental() bool { return false }

var codexDisabled = []string{"shell_tool", "code_mode_host", "apps", "plugins", "browser_use", "computer_use", "image_generation"}

func (codexCLI) taskCmd(req TaskRequest, dir string) (cmdSpec, error) {
	args := []string{
		"exec", "--json", "--skip-git-repo-check", "--ephemeral", "--ignore-user-config", "--ignore-rules",
		"-C", dir, "-s", "read-only", "-c", `approval_policy="never"`, "-c", `web_search="disabled"`,
	}
	for _, f := range codexDisabled {
		args = append(args, "--disable", f)
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if len(req.Schema) > 0 {
		path := filepath.Join(dir, "schema.json")
		if err := os.WriteFile(path, req.Schema, 0o600); err != nil {
			return cmdSpec{}, err
		}
		args = append(args, "--output-schema", path)
	}
	var env []string
	if req.Mode == ModeAct {
		args = append(args,
			"-c", "mcp_servers.molo.url="+tomlString(req.MCP.URL),
			"-c", `mcp_servers.molo.bearer_token_env_var="MOLO_MCP_TOKEN"`)
		if len(req.Tools) > 0 {
			tools := make([]string, len(req.Tools))
			for i, t := range req.Tools {
				tools[i] = tomlString(t)
			}
			args = append(args, "-c", "mcp_servers.molo.enabled_tools=["+strings.Join(tools, ",")+"]")
		}
		env = append(env, "MOLO_MCP_TOKEN="+req.MCP.Token)
	}
	if req.APIKey != "" {
		env = append(env, "CODEX_API_KEY="+req.APIKey)
	}
	prompt := req.Prompt
	if req.System != "" {
		prompt = "<instructions>\n" + req.System + "\n</instructions>\n\n" + prompt
	}
	return cmdSpec{args: append(args, "-"), env: env, stdin: prompt}, nil
}

func tomlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (codexCLI) parser(req TaskRequest) lineParser {
	return &codexParser{schema: req.Schema, model: req.Model, started: map[string]bool{}}
}

type codexItem struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Message   string          `json:"message"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Status    string          `json:"status"`
	Command   string          `json:"command"`
	ExitCode  *int            `json:"exit_code"`
	Result    *struct {
		Content any `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type codexLine struct {
	Type    string    `json:"type"`
	Item    codexItem `json:"item"`
	Message string    `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
	} `json:"usage"`
}

type codexParser struct {
	schema    json.RawMessage
	model     string
	started   map[string]bool
	answer    string
	turns     int
	in, out   int64
	completed bool
	failed    bool
	errMsg    string
}

func (p *codexParser) feed(line []byte) []Event {
	var m codexLine
	if err := json.Unmarshal(line, &m); err != nil {
		return []Event{{Type: EventLog, Text: string(line)}}
	}
	it := m.Item
	switch m.Type {
	case "thread.started":
		return []Event{{Type: EventInit, Text: p.model}}
	case "item.started":
		if it.Type == "mcp_tool_call" {
			p.started[it.ID] = true
			return []Event{codexCall(it)}
		}
	case "item.completed":
		switch it.Type {
		case "agent_message":
			p.answer = it.Text
			return []Event{{Type: EventText, Text: it.Text}}
		case "mcp_tool_call":
			var evs []Event
			if !p.started[it.ID] {
				evs = append(evs, codexCall(it))
			}
			res := Event{Type: EventToolResult, Tool: it.Tool, ToolID: it.ID, IsError: it.Status == "failed" || it.Error != nil}
			if it.Result != nil {
				res.Text = contentText(it.Result.Content)
			}
			if it.Error != nil && it.Error.Message != "" {
				res.Text = it.Error.Message
			}
			return append(evs, res)
		case "command_execution":
			text := "command: " + it.Command
			if it.ExitCode != nil {
				text += " (exit " + strconv.Itoa(*it.ExitCode) + ")"
			}
			return []Event{{Type: EventLog, Text: text}}
		case "error":
			return []Event{{Type: EventLog, Text: it.Message}}
		}
	case "turn.completed":
		p.turns++
		p.completed = true
		p.in += m.Usage.InputTokens
		p.out += m.Usage.OutputTokens
	case "turn.failed":
		p.failed = true
		p.errMsg = m.Error.Message
		return []Event{{Type: EventError, Text: m.Error.Message}}
	case "error":
		if strings.HasPrefix(m.Message, "Reconnecting") {
			return []Event{{Type: EventLog, Text: m.Message}}
		}
		p.errMsg = m.Message
		return []Event{{Type: EventError, Text: m.Message}}
	}
	return nil
}

func codexCall(it codexItem) Event {
	return Event{Type: EventToolCall, Tool: it.Tool, ToolID: it.ID, Args: it.Arguments}
}

func (p *codexParser) stderr(string) bool { return false }
func (p *codexParser) done() bool         { return p.completed || p.failed }

func (p *codexParser) finish() *Result {
	if !p.completed && !p.failed && p.errMsg == "" {
		return nil
	}
	r := &Result{Turns: p.turns, InputTokens: p.in, OutputTokens: p.out, Model: p.model, Answer: p.answer}
	if p.completed && !p.failed {
		r.Status = StatusOK
		r.Structured = structuredFrom(p.answer, p.schema)
		return r
	}
	r.Status, r.Code, r.Error = StatusFailed, CodeFailed, p.errMsg
	for _, s := range []string{"401 Unauthorized", "Not logged in", "not logged in", "Missing bearer"} {
		if strings.Contains(p.errMsg, s) {
			r.Code = CodeLogin
		}
	}
	return r
}

func (codexCLI) status(ctx context.Context, run runFunc, b *Backend) {
	if out, _, err := run(ctx, "--version"); err == nil {
		f := strings.Fields(out)
		if len(f) > 0 {
			b.Version = f[len(f)-1]
		}
	}
	out, code, err := run(ctx, "login", "status")
	if err != nil {
		b.Error = err.Error()
		return
	}
	in := code == 0
	b.LoggedIn = &in
	if in {
		b.Method = firstLine(stripANSI(out))
	}
}

func (codexCLI) loginCmd(bin string) []string { return []string{bin, "login", "--device-auth"} }

var (
	codexCode    = regexp.MustCompile(`^[A-Z0-9]{4,}-[A-Z0-9]{4,}$`)
	codexExpires = regexp.MustCompile(`expires in (\d+) minutes`)
)

func (codexCLI) loginLine(line string, l *SignIn) bool {
	s := strings.TrimSpace(stripANSI(line))
	if u := findURL(s); u != "" && l.URL == "" {
		l.URL = u
	}
	if m := codexExpires.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		l.ExpiresAt = l.StartedAt.Add(time.Duration(n) * time.Minute)
	}
	if codexCode.MatchString(s) && l.UserCode == "" {
		l.UserCode = s
	}
	return l.URL != "" && l.UserCode != ""
}

func (codexCLI) logoutArgs() []string { return []string{"logout"} }

func (codexCLI) installScript() string {
	return `set -euo pipefail
case "$(uname -m)" in
  aarch64|arm64) a=aarch64 ;;
  x86_64|amd64) a=x86_64 ;;
  *) echo "unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
curl -fsSL -o "$t/codex.tar.gz" "https://github.com/openai/codex/releases/latest/download/codex-$a-unknown-linux-musl.tar.gz"
tar -xzf "$t/codex.tar.gz" -C "$t"
mkdir -p "$HOME/.local/bin"
install -m 0755 "$t/codex-$a-unknown-linux-musl" "$HOME/.local/bin/codex"
`
}
