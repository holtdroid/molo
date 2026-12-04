// Package agentd is molo-agentd, the daemon inside the molo-agent container:
// it runs the vendors' unmodified CLIs (Claude Code, Codex CLI, Antigravity
// CLI) as subprocesses for the Molo server and turns their output into one
// event stream. These types are the HTTP API between the server and the
// daemon; Client is the server's side of it.
package agentd

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

const (
	BackendClaude = "claude"
	BackendCodex  = "codex"
	BackendAgy    = "agy"
	BackendFake   = "fake"
)

// Backends are the real CLIs in the order Molo offers them.
var Backends = []string{BackendClaude, BackendCodex, BackendAgy}

const (
	ModeAnswer = "answer"
	ModeAct    = "act"
)

const (
	StatusRunning  = "running"
	StatusOK       = "ok"
	StatusFailed   = "failed"
	StatusCanceled = "canceled"
	StatusTimeout  = "timeout"
)

const (
	EventInit       = "init"
	EventText       = "text"
	EventToolCall   = "tool_call"
	EventToolResult = "tool_result"
	EventLog        = "log"
	EventError      = "error"
	EventResult     = "result"
)

const (
	CodeBusy         = "agent_busy"
	CodeUnconfigured = "agent_unconfigured"
	CodeLogin        = "agent_login"
	CodeTimeout      = "agent_timeout"
	CodeFailed       = "agent_failed"
	CodeInvalid      = "agent_invalid"
	CodeNotFound     = "agent_not_found"
	CodeUnauthorized = "agent_unauthorized"
)

// DefaultListen is where the daemon listens inside the molo-agent network.
const DefaultListen = ":8090"

// TaskRequest is one task for one CLI run.
type TaskRequest struct {
	ID      string `json:"id"`
	Backend string `json:"backend"`
	// Mode answer runs the CLI without tools; act gives it Molo's MCP.
	Mode   string          `json:"mode"`
	Prompt string          `json:"prompt"`
	System string          `json:"system,omitempty"`
	Schema json.RawMessage `json:"schema,omitempty"`
	MCP    *MCPServer      `json:"mcp,omitempty"`
	// Tools are the MCP tool names the CLI may call in act mode, e.g. molo_look.
	Tools      []string `json:"tools,omitempty"`
	MaxTurns   int      `json:"maxTurns,omitempty"`
	TimeoutSec int      `json:"timeoutSec,omitempty"`
	Model      string   `json:"model,omitempty"`
	// APIKey switches the CLI to API billing for this task only; the daemon
	// never writes it to disk or to an event. Empty uses the CLI's own sign-in.
	APIKey       string  `json:"apiKey,omitempty"`
	MaxBudgetUSD float64 `json:"maxBudgetUsd,omitempty"`
}

// MCPServer is Molo's MCP endpoint and the task's short-lived bearer token.
type MCPServer struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// Event is one step of a task as the CLI reported it.
type Event struct {
	Seq     int             `json:"seq"`
	At      time.Time       `json:"at"`
	Type    string          `json:"type" enum:"init,text,tool_call,tool_result,log,error,result"`
	Text    string          `json:"text,omitempty"`
	Tool    string          `json:"tool,omitempty"`
	ToolID  string          `json:"toolId,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	IsError bool            `json:"isError,omitempty"`
	Result  *Result         `json:"result,omitempty"`
}

// Result is how a task ended.
type Result struct {
	Status       string          `json:"status" enum:"ok,failed,canceled,timeout"`
	Answer       string          `json:"answer,omitempty"`
	Structured   json.RawMessage `json:"structured,omitempty"`
	Turns        int             `json:"turns,omitempty"`
	DurationMS   int64           `json:"durationMs,omitempty"`
	CostUSD      *float64        `json:"costUsd,omitempty"`
	InputTokens  int64           `json:"inputTokens,omitempty"`
	OutputTokens int64           `json:"outputTokens,omitempty"`
	Model        string          `json:"model,omitempty"`
	Code         string          `json:"code,omitempty"`
	Error        string          `json:"error,omitempty"`
}

// TaskState is a task the daemon knows of; it forgets finished tasks after
// an hour.
type TaskState struct {
	ID        string    `json:"id"`
	Backend   string    `json:"backend"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"startedAt"`
	Events    []Event   `json:"events"`
	Result    *Result   `json:"result,omitempty"`
}

// Backend is a CLI's install and sign-in state.
type Backend struct {
	Name       string     `json:"name"`
	Installed  bool       `json:"installed"`
	Installing bool       `json:"installing,omitempty"`
	Version    string     `json:"version,omitempty"`
	LoggedIn   *bool      `json:"loggedIn,omitempty" doc:"empty when the CLI has no way to tell without a model call"`
	Account    string     `json:"account,omitempty"`
	Method     string     `json:"method,omitempty" doc:"subscription or api-key, as the CLI reports it"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	Login      *SignIn    `json:"login,omitempty"`
	Busy       bool       `json:"busy,omitempty"`
	Error      string     `json:"error,omitempty"`
	CheckedAt  time.Time  `json:"checkedAt"`
	Experiment bool       `json:"experimental,omitempty"`
}

// SignIn is a sign-in the owner is finishing in their browser.
type SignIn struct {
	URL string `json:"url" doc:"the vendor's page to open"`
	// UserCode is shown to the owner to type on the vendor's page (device flow).
	UserCode string `json:"userCode,omitempty"`
	// NeedsCode: the vendor's page shows a code the owner pastes back.
	NeedsCode bool      `json:"needsCode"`
	StartedAt time.Time `json:"startedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Done      bool      `json:"done,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type Health struct {
	Version  string    `json:"version"`
	Backends []Backend `json:"backends"`
	Proxy    string    `json:"proxy,omitempty" doc:"the egress proxy host the CLIs use"`
}

type CodeInput struct {
	Code string `json:"code"`
}

// ErrorBody is every error answer: 400 invalid, 401, 404, 409 busy.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ProxyPassword is the egress proxy password derived from the daemon secret:
// the daemon hands it to the CLIs, which never see the secret itself.
func ProxyPassword(secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("molo-agent-egress"))
	return hex.EncodeToString(m.Sum(nil))
}
