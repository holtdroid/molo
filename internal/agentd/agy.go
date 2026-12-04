package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type agyCLI struct{}

func (agyCLI) name() string       { return BackendAgy }
func (agyCLI) experimental() bool { return true }

func (agyCLI) taskCmd(req TaskRequest, dir string) (cmdSpec, error) {
	prompt := req.Prompt
	if req.System != "" {
		prompt = "<instructions>\n" + req.System + "\n</instructions>\n\n" + prompt
	}
	args := []string{"-p", prompt, "--output-format", "stream-json", "--print-timeout", strconv.Itoa(req.TimeoutSec) + "s", "--disable-slash-commands"}
	if len(req.Schema) > 0 {
		path := filepath.Join(dir, "schema.json")
		if err := os.WriteFile(path, req.Schema, 0o600); err != nil {
			return cmdSpec{}, err
		}
		args = append(args, "--json-schema", path)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	args = append(args, "--settings", agySettings(req))
	if req.Mode == ModeAct {
		if err := os.MkdirAll(filepath.Join(dir, ".agents"), 0o700); err != nil {
			return cmdSpec{}, err
		}
		cfg := map[string]any{"mcpServers": map[string]any{"molo": map[string]any{
			"serverUrl": req.MCP.URL,
			"headers":   map[string]string{"Authorization": "Bearer " + req.MCP.Token},
		}}}
		if err := writeJSONFile(filepath.Join(dir, ".agents", "mcp_config.json"), cfg); err != nil {
			return cmdSpec{}, err
		}
	}
	var env []string
	if req.APIKey != "" {
		env = append(env, "GEMINI_API_KEY="+req.APIKey)
	}
	return cmdSpec{args: args, env: env}, nil
}

func (agyCLI) parser(req TaskRequest) lineParser {
	return &agyParser{schema: req.Schema, model: req.Model, text: map[int]*strings.Builder{}, called: map[int]bool{}}
}

type agyLine struct {
	Event      string `json:"event"`
	StepUpdate struct {
		StepIndex int    `json:"step_index"`
		State     string `json:"state"`
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
		ToolName  string `json:"tool_name"`
		ToolInfo  struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
			Output     any             `json:"output"`
			Error      any             `json:"error"`
		} `json:"tool_info"`
	} `json:"step_update"`
	Result struct {
		Status           string          `json:"status"`
		Response         string          `json:"response"`
		Error            string          `json:"error"`
		DurationSeconds  float64         `json:"duration_seconds"`
		NumTurns         int             `json:"num_turns"`
		StructuredOutput json.RawMessage `json:"structured_output"`
		Usage            struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"result"`
}

type agyParser struct {
	schema json.RawMessage
	model  string
	text   map[int]*strings.Builder
	called map[int]bool
	login  bool
	res    *Result
}

func (p *agyParser) feed(line []byte) []Event {
	var m agyLine
	if err := json.Unmarshal(line, &m); err != nil {
		return []Event{{Type: EventLog, Text: string(line)}}
	}
	switch m.Event {
	case "init":
		return []Event{{Type: EventInit, Text: p.model}}
	case "step_update":
		return p.step(m)
	case "result":
		p.res = p.result(m)
	}
	return nil
}

func (p *agyParser) step(m agyLine) []Event {
	s := m.StepUpdate
	id := strconv.Itoa(s.StepIndex)
	switch s.StepType {
	case "agent_response":
		b := p.text[s.StepIndex]
		if b == nil {
			b = &strings.Builder{}
			p.text[s.StepIndex] = b
		}
		b.WriteString(s.TextDelta)
		if s.State == "DONE" {
			delete(p.text, s.StepIndex)
			if t := b.String(); strings.TrimSpace(t) != "" {
				return []Event{{Type: EventText, Text: t}}
			}
		}
	case "tool":
		name := s.ToolName
		if name == "" {
			name = s.ToolInfo.Name
		}
		var evs []Event
		if !p.called[s.StepIndex] && name != "" {
			p.called[s.StepIndex] = true
			evs = append(evs, Event{Type: EventToolCall, Tool: name, ToolID: id, Args: s.ToolInfo.Parameters})
		}
		if s.State == "DONE" {
			errText := contentText(s.ToolInfo.Error)
			text := contentText(s.ToolInfo.Output)
			if errText != "" {
				text = errText
			}
			evs = append(evs, Event{Type: EventToolResult, Tool: name, ToolID: id, Text: text, IsError: errText != ""})
		}
		return evs
	}
	return nil
}

func (p *agyParser) result(m agyLine) *Result {
	r := m.Result
	res := &Result{
		Turns:        r.NumTurns,
		DurationMS:   int64(r.DurationSeconds * 1000),
		InputTokens:  r.Usage.InputTokens,
		OutputTokens: r.Usage.OutputTokens,
		Model:        p.model,
		Answer:       r.Response,
	}
	if r.Status == "SUCCESS" {
		res.Status = StatusOK
		if res.Structured = rawOrNil(r.StructuredOutput); res.Structured == nil {
			res.Structured = structuredFrom(r.Response, p.schema)
		}
		return res
	}
	res.Status, res.Code, res.Error = StatusFailed, CodeFailed, r.Error
	if res.Error == "" {
		res.Error = strings.ToLower(r.Status)
	}
	if strings.Contains(strings.ToLower(r.Error), "authentication") {
		res.Code = CodeLogin
	}
	return res
}

func (p *agyParser) stderr(line string) bool {
	if strings.Contains(line, "Authentication required") {
		p.login = true
		return true
	}
	return false
}

func (p *agyParser) done() bool { return p.res != nil }

func (p *agyParser) finish() *Result {
	if p.login && (p.res == nil || p.res.Status != StatusOK) {
		return &Result{Status: StatusFailed, Code: CodeLogin, Error: "agy is not signed in", Model: p.model}
	}
	return p.res
}

func (agyCLI) status(ctx context.Context, run runFunc, b *Backend) {
	if out, _, err := run(ctx, "--version"); err == nil {
		b.Version = firstField(out)
	}
}

// loginCmd runs agy under util-linux script: agy offers the URL flow only
// when stdin is a terminal, and a pipe is not one.
func (agyCLI) loginCmd(bin string) []string {
	return []string{"script", "-qfec", shellQuote(bin) + " -p 'Reply with OK' --output-format json", "/dev/null"}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (agyCLI) loginLine(line string, l *SignIn) bool {
	if u := findURL(line); u != "" && l.URL == "" {
		l.URL = u
		l.NeedsCode = true
		l.ExpiresAt = l.StartedAt.Add(60 * time.Second)
	}
	return l.URL != ""
}

func (agyCLI) logoutArgs() []string { return nil }

func (agyCLI) installScript() string {
	return "set -euo pipefail\ncurl -fsSL https://antigravity.google/cli/install.sh | bash\n"
}

// agySettings lets a task call the granted molo tools without a prompt,
// which print mode would deny, and denies agy's own commands, writes, web
// access and its sign-in file.
func agySettings(req TaskRequest) string {
	allow := []string{}
	if req.Mode == ModeAct {
		for _, t := range req.Tools {
			allow = append(allow, "mcp(molo/"+t+")")
		}
	}
	deny := []string{"command(*)", "unsandboxed(*)", "write_file(*)", "read_url(*)", "execute_url(*)"}
	if home, err := os.UserHomeDir(); err == nil {
		deny = append(deny, "read_file("+filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")+")")
	}
	raw, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": allow, "deny": deny}})
	return string(raw)
}
