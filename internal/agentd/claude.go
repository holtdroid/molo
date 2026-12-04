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

const claudeToolPrefix = "mcp__molo__"

type claudeCLI struct{}

func (claudeCLI) name() string       { return BackendClaude }
func (claudeCLI) experimental() bool { return false }

func (claudeCLI) taskCmd(req TaskRequest, dir string) (cmdSpec, error) {
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose", "--input-format", "text",
		"--no-session-persistence", "--permission-prompts", "none", "--strict-mcp-config", "--tools", "",
	}
	if req.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(req.MaxTurns))
	}
	if req.System != "" {
		args = append(args, "--append-system-prompt", req.System)
	}
	if len(req.Schema) > 0 {
		args = append(args, "--json-schema", string(req.Schema))
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Mode == ModeAct {
		cfg := map[string]any{"mcpServers": map[string]any{"molo": map[string]any{
			"type": "http", "url": req.MCP.URL,
			"headers": map[string]string{"Authorization": "Bearer " + req.MCP.Token},
		}}}
		path := filepath.Join(dir, "mcp.json")
		if err := writeJSONFile(path, cfg); err != nil {
			return cmdSpec{}, err
		}
		allowed := "mcp__molo"
		if len(req.Tools) > 0 {
			names := make([]string, len(req.Tools))
			for i, t := range req.Tools {
				names[i] = claudeToolPrefix + t
			}
			allowed = strings.Join(names, ",")
		}
		args = append(args, "--mcp-config", path, "--allowedTools", allowed)
	}
	env := []string{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}
	if req.APIKey != "" {
		env = append(env, "ANTHROPIC_API_KEY="+req.APIKey)
		if req.MaxBudgetUSD > 0 {
			args = append(args, "--max-budget-usd", strconv.FormatFloat(req.MaxBudgetUSD, 'f', -1, 64))
		}
	}
	return cmdSpec{args: args, env: env, stdin: req.Prompt}, nil
}

func (claudeCLI) parser(req TaskRequest) lineParser {
	return &claudeParser{schema: req.Schema, tools: map[string]string{}}
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   any             `json:"content"`
	IsError   bool            `json:"is_error"`
}

type claudeLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Model   string `json:"model"`
	Message struct {
		Content []claudeBlock `json:"content"`
	} `json:"message"`
	IsAPIError       bool            `json:"is_api_error_message"`
	APIError         json.RawMessage `json:"api_error"`
	IsError          bool            `json:"is_error"`
	Result           string          `json:"result"`
	TotalCostUSD     *float64        `json:"total_cost_usd"`
	NumTurns         int             `json:"num_turns"`
	DurationMS       int64           `json:"duration_ms"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Usage            struct {
		InputTokens   int64 `json:"input_tokens"`
		OutputTokens  int64 `json:"output_tokens"`
		CacheCreation int64 `json:"cache_creation_input_tokens"`
		CacheRead     int64 `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type claudeParser struct {
	schema json.RawMessage
	model  string
	tools  map[string]string
	res    *Result
}

func (p *claudeParser) feed(line []byte) []Event {
	var m claudeLine
	if err := json.Unmarshal(line, &m); err != nil {
		return []Event{{Type: EventLog, Text: string(line)}}
	}
	switch m.Type {
	case "system":
		if m.Subtype == "init" {
			p.model = m.Model
			return []Event{{Type: EventInit, Text: m.Model}}
		}
		return []Event{{Type: EventLog, Text: "system: " + m.Subtype}}
	case "assistant":
		var evs []Event
		for _, b := range m.Message.Content {
			switch {
			case b.Type == "text" && m.IsAPIError:
				evs = append(evs, Event{Type: EventError, Text: b.Text})
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				evs = append(evs, Event{Type: EventText, Text: b.Text})
			case b.Type == "tool_use":
				name := strings.TrimPrefix(b.Name, claudeToolPrefix)
				p.tools[b.ID] = name
				evs = append(evs, Event{Type: EventToolCall, Tool: name, ToolID: b.ID, Args: b.Input})
			}
		}
		return evs
	case "user":
		var evs []Event
		for _, b := range m.Message.Content {
			if b.Type == "tool_result" {
				evs = append(evs, Event{Type: EventToolResult, Tool: p.tools[b.ToolUseID], ToolID: b.ToolUseID, Text: contentText(b.Content), IsError: b.IsError})
			}
		}
		return evs
	case "result":
		p.res = p.result(m)
	}
	return nil
}

func (p *claudeParser) result(m claudeLine) *Result {
	r := &Result{
		Turns:        m.NumTurns,
		DurationMS:   m.DurationMS,
		CostUSD:      m.TotalCostUSD,
		InputTokens:  m.Usage.InputTokens + m.Usage.CacheCreation + m.Usage.CacheRead,
		OutputTokens: m.Usage.OutputTokens,
		Model:        p.model,
	}
	var apiErr string
	_ = json.Unmarshal(m.APIError, &apiErr)
	if !m.IsError && m.Subtype == "success" {
		r.Status = StatusOK
		r.Answer = m.Result
		if r.Structured = rawOrNil(m.StructuredOutput); r.Structured == nil {
			r.Structured = structuredFrom(m.Result, p.schema)
		}
		return r
	}
	r.Status = StatusFailed
	r.Code = CodeFailed
	r.Error = m.Result
	if r.Error == "" {
		r.Error = m.Subtype
	}
	if apiErr == "no_credential" || strings.Contains(m.Result, "Not logged in") {
		r.Code = CodeLogin
	}
	return r
}

func (p *claudeParser) stderr(string) bool { return false }
func (p *claudeParser) done() bool         { return p.res != nil }
func (p *claudeParser) finish() *Result    { return p.res }

func (claudeCLI) status(ctx context.Context, run runFunc, b *Backend) {
	if out, _, err := run(ctx, "--version"); err == nil {
		b.Version = firstField(out)
	}
	out, code, err := run(ctx, "auth", "status", "--json")
	if err != nil {
		b.Error = err.Error()
		return
	}
	var st map[string]any
	_ = json.Unmarshal([]byte(out), &st)
	in := code == 0
	if v, ok := st["loggedIn"].(bool); ok {
		in = in && v
	}
	b.LoggedIn = &in
	if !in {
		return
	}
	b.Account = accountOf(st)
	for _, k := range []string{"subscriptionType", "authMethod"} {
		if s, ok := st[k].(string); ok && s != "" && s != "none" {
			b.Method = s
			break
		}
	}
	b.ExpiresAt = timeOf(st["loginExpiresAt"])
}

func accountOf(st map[string]any) string {
	for _, k := range []string{"email", "account", "emailAddress", "orgName"} {
		switch v := st[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any:
			if a := accountOf(v); a != "" {
				return a
			}
		}
	}
	return ""
}

func timeOf(v any) *time.Time {
	var t time.Time
	switch x := v.(type) {
	case string:
		p, err := time.Parse(time.RFC3339, x)
		if err != nil {
			return nil
		}
		t = p
	case float64:
		if x <= 0 {
			return nil
		}
		if x > 1e12 {
			t = time.UnixMilli(int64(x))
		} else {
			t = time.Unix(int64(x), 0)
		}
	default:
		return nil
	}
	t = t.UTC()
	return &t
}

func firstField(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func (claudeCLI) loginCmd(bin string) []string { return []string{bin, "auth", "login", "--claudeai"} }

func (claudeCLI) loginLine(line string, l *SignIn) bool {
	if u := findURL(line); u != "" && l.URL == "" {
		l.URL = u
		l.NeedsCode = true
	}
	return l.URL != ""
}

func (claudeCLI) logoutArgs() []string { return []string{"auth", "logout"} }

func (claudeCLI) installScript() string {
	return "set -euo pipefail\ncurl -fsSL https://claude.ai/install.sh | bash\n"
}

func writeJSONFile(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
