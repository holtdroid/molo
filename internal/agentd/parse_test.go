package agentd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

type brief struct {
	Type, Text, Tool, ToolID string
	IsError                  bool
}

func feedAll(p lineParser, lines ...string) []brief {
	var out []brief
	for _, l := range lines {
		for _, e := range p.feed([]byte(l)) {
			out = append(out, brief{e.Type, e.Text, e.Tool, e.ToolID, e.IsError})
		}
	}
	return out
}

func sameEvents(t *testing.T, got, want []brief) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("events = %+v, want %+v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestClaudeParser(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		lines  []string
		events []brief
		want   Result
	}{
		{
			name: "act with a tool call",
			lines: []string{
				`{"type":"system","subtype":"init","cwd":"/tmp","tools":["mcp__molo__molo_look"],"model":"claude-test"}`,
				`{"type":"assistant","message":{"content":[{"type":"text","text":"Looking."},{"type":"tool_use","id":"tu1","name":"mcp__molo__molo_look","input":{"action":"devices"}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":[{"type":"text","text":"pixel-1 running"},{"type":"image","source":{"data":"AAAA"}}],"is_error":false}]}}`,
				`{"type":"assistant","message":{"content":[{"type":"text","text":"One device."}]}}`,
				`{"type":"result","subtype":"success","is_error":false,"result":"One device.","total_cost_usd":0.012,"num_turns":2,"duration_ms":750,"usage":{"input_tokens":10,"cache_read_input_tokens":5,"output_tokens":7}}`,
			},
			events: []brief{
				{Type: EventInit, Text: "claude-test"},
				{Type: EventText, Text: "Looking."},
				{Type: EventToolCall, Tool: "molo_look", ToolID: "tu1"},
				{Type: EventToolResult, Tool: "molo_look", ToolID: "tu1", Text: "pixel-1 running\n[image]"},
				{Type: EventText, Text: "One device."},
			},
			want: Result{Status: StatusOK, Answer: "One device.", Turns: 2, DurationMS: 750, InputTokens: 15, OutputTokens: 7, Model: "claude-test"},
		},
		{
			name:   "structured output",
			schema: `{"type":"object"}`,
			lines: []string{
				`{"type":"result","subtype":"success","is_error":false,"result":"","num_turns":1,"structured_output":{"ok":true}}`,
			},
			want: Result{Status: StatusOK, Turns: 1, Structured: json.RawMessage(`{"ok":true}`)},
		},
		{
			name: "not logged in",
			lines: []string{
				`{"type":"assistant","message":{"content":[{"type":"text","text":"Not logged in · Please run /login"}]},"error":"authentication_failed","is_api_error_message":true,"api_error":"no_credential"}`,
				`{"type":"result","subtype":"success","is_error":true,"api_error":"no_credential","result":"Not logged in · Please run /login","num_turns":1,"total_cost_usd":0}`,
			},
			events: []brief{{Type: EventError, Text: "Not logged in · Please run /login"}},
			want:   Result{Status: StatusFailed, Code: CodeLogin, Error: "Not logged in · Please run /login", Turns: 1},
		},
		{
			name:  "max turns",
			lines: []string{`{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":3}`},
			want:  Result{Status: StatusFailed, Code: CodeFailed, Error: "error_max_turns", Turns: 3},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := claudeCLI{}.parser(TaskRequest{Schema: json.RawMessage(tc.schema)})
			sameEvents(t, feedAll(p, tc.lines...), tc.events)
			if !p.done() {
				t.Fatal("not done after the result line")
			}
			checkResult(t, p.finish(), tc.want)
		})
	}
}

func checkResult(t *testing.T, got *Result, want Result) {
	t.Helper()
	if got == nil {
		t.Fatal("no result")
	}
	if got.Status != want.Status || got.Code != want.Code || got.Answer != want.Answer || got.Error != want.Error ||
		got.Turns != want.Turns || got.InputTokens != want.InputTokens || got.OutputTokens != want.OutputTokens ||
		(want.Model != "" && got.Model != want.Model) || (want.DurationMS != 0 && got.DurationMS != want.DurationMS) ||
		string(got.Structured) != string(want.Structured) {
		t.Fatalf("result = %+v (structured %s), want %+v", *got, got.Structured, want)
	}
}

func TestCodexParser(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		lines  []string
		events []brief
		want   *Result
	}{
		{
			name:   "tool call and structured answer",
			schema: `{"type":"object"}`,
			lines: []string{
				`{"type":"thread.started","thread_id":"th1"}`,
				`{"type":"turn.started"}`,
				`{"type":"item.completed","item":{"id":"item_0","type":"reasoning","text":"thinking"}}`,
				`{"type":"item.started","item":{"id":"item_1","type":"mcp_tool_call","server":"molo","tool":"molo_look","arguments":{"action":"devices"},"status":"in_progress"}}`,
				`{"type":"item.completed","item":{"id":"item_1","type":"mcp_tool_call","server":"molo","tool":"molo_look","arguments":{"action":"devices"},"result":{"content":[{"type":"text","text":"pixel-1"}]},"error":null,"status":"completed"}}`,
				`{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"ls","exit_code":0,"status":"completed"}}`,
				`{"type":"item.completed","item":{"id":"item_3","type":"agent_message","text":"{\"devices\":1}"}}`,
				`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":50,"output_tokens":20}}`,
			},
			events: []brief{
				{Type: EventInit},
				{Type: EventToolCall, Tool: "molo_look", ToolID: "item_1"},
				{Type: EventToolResult, Tool: "molo_look", ToolID: "item_1", Text: "pixel-1"},
				{Type: EventLog, Text: "command: ls (exit 0)"},
				{Type: EventText, Text: `{"devices":1}`},
			},
			want: &Result{Status: StatusOK, Answer: `{"devices":1}`, Turns: 1, InputTokens: 100, OutputTokens: 20, Structured: json.RawMessage(`{"devices":1}`)},
		},
		{
			name: "failed tool without a start",
			lines: []string{
				`{"type":"item.completed","item":{"id":"i1","type":"mcp_tool_call","server":"molo","tool":"molo_do","arguments":{},"result":null,"error":{"message":"denied"},"status":"failed"}}`,
				`{"type":"item.completed","item":{"id":"i2","type":"agent_message","text":"Could not."}}`,
				`{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}`,
			},
			events: []brief{
				{Type: EventToolCall, Tool: "molo_do", ToolID: "i1"},
				{Type: EventToolResult, Tool: "molo_do", ToolID: "i1", Text: "denied", IsError: true},
				{Type: EventText, Text: "Could not."},
			},
			want: &Result{Status: StatusOK, Answer: "Could not.", Turns: 1, InputTokens: 1, OutputTokens: 1},
		},
		{
			name: "not logged in",
			lines: []string{
				`{"type":"thread.started","thread_id":"th1"}`,
				`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Code Mode is unavailable"}}`,
				`{"type":"error","message":"Reconnecting... 2/5 (unexpected status 401 Unauthorized: Missing bearer or basic authentication in header)"}`,
				`{"type":"error","message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"}`,
				`{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"}}`,
			},
			events: []brief{
				{Type: EventInit},
				{Type: EventLog, Text: "Code Mode is unavailable"},
				{Type: EventLog, Text: "Reconnecting... 2/5 (unexpected status 401 Unauthorized: Missing bearer or basic authentication in header)"},
				{Type: EventError, Text: "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"},
				{Type: EventError, Text: "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"},
			},
			want: &Result{Status: StatusFailed, Code: CodeLogin, Error: "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"},
		},
		{
			name:   "no turn at all",
			lines:  []string{`not json`},
			events: []brief{{Type: EventLog, Text: "not json"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := codexCLI{}.parser(TaskRequest{Schema: json.RawMessage(tc.schema)})
			sameEvents(t, feedAll(p, tc.lines...), tc.events)
			got := p.finish()
			if tc.want == nil {
				if got != nil {
					t.Fatalf("result = %+v, want none", got)
				}
				return
			}
			checkResult(t, got, *tc.want)
		})
	}
}

func TestAgyParser(t *testing.T) {
	cases := []struct {
		name   string
		lines  []string
		stderr []string
		events []brief
		want   Result
	}{
		{
			name: "text deltas and a tool",
			lines: []string{
				`{"event":"init","conversation_id":"c1"}`,
				`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"user_input"}}`,
				`{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"molo_look","tool_info":{"name":"molo_look","parameters":{"action":"devices"}}}}`,
				`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool","tool_name":"molo_look","tool_info":{"name":"molo_look","parameters":{"action":"devices"},"output":"pixel-1"}}}`,
				`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"One "}}`,
				`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"device"}}`,
				`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"."}}`,
				`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"One device.","duration_seconds":1.5,"num_turns":2,"usage":{"input_tokens":30,"output_tokens":4}}}`,
			},
			events: []brief{
				{Type: EventInit},
				{Type: EventToolCall, Tool: "molo_look", ToolID: "1"},
				{Type: EventToolResult, Tool: "molo_look", ToolID: "1", Text: "pixel-1"},
				{Type: EventText, Text: "One device."},
			},
			want: Result{Status: StatusOK, Answer: "One device.", Turns: 2, DurationMS: 1500, InputTokens: 30, OutputTokens: 4},
		},
		{
			name:   "sign-in required",
			stderr: []string{"Authentication required. Please visit the URL to log in:"},
			lines: []string{
				`{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"authentication failed or timed out","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0},"finished_reason":"error"}}`,
			},
			want: Result{Status: StatusFailed, Code: CodeLogin, Error: "agy is not signed in"},
		},
		{
			name: "error result",
			lines: []string{
				`{"event":"result","result":{"status":"ERROR","error":"quota exhausted"}}`,
			},
			want: Result{Status: StatusFailed, Code: CodeFailed, Error: "quota exhausted"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := agyCLI{}.parser(TaskRequest{})
			for _, l := range tc.stderr {
				if !p.stderr(l) {
					t.Fatalf("stderr %q did not stop the task", l)
				}
			}
			sameEvents(t, feedAll(p, tc.lines...), tc.events)
			checkResult(t, p.finish(), tc.want)
		})
	}
}

func TestLoginLines(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		c     cli
		lines []string
		want  SignIn
	}{
		{
			name: "claude",
			c:    claudeCLI{},
			lines: []string{
				"If the browser didn't open, visit:",
				"https://claude.ai/oauth/authorize?code=true&client_id=x&state=y",
			},
			want: SignIn{URL: "https://claude.ai/oauth/authorize?code=true&client_id=x&state=y", NeedsCode: true},
		},
		{
			name: "codex",
			c:    codexCLI{},
			lines: []string{
				"1. Open this link in your browser and sign in to your account",
				"   \x1b[94mhttps://auth.openai.com/codex/device\x1b[0m",
				"2. Enter this one-time code \x1b[90m(expires in 15 minutes)\x1b[0m",
				"   \x1b[94mABCD-12345\x1b[0m",
			},
			want: SignIn{URL: "https://auth.openai.com/codex/device", UserCode: "ABCD-12345", ExpiresAt: start.Add(15 * time.Minute)},
		},
		{
			name: "agy",
			c:    agyCLI{},
			lines: []string{
				"Authentication required. Please visit the URL to log in:",
				"  https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=x",
				"Waiting for authentication (timeout 60s)...",
			},
			want: SignIn{URL: "https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=x", NeedsCode: true, ExpiresAt: start.Add(time.Minute)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := SignIn{StartedAt: start}
			ready := false
			for _, line := range tc.lines {
				ready = tc.c.loginLine(line, &l)
			}
			tc.want.StartedAt = start
			if !ready || l != tc.want {
				t.Fatalf("login = %+v ready %v, want %+v", l, ready, tc.want)
			}
		})
	}
}

func TestClipAndScrub(t *testing.T) {
	long := strings.Repeat("é", clipText)
	if got := clip(long, clipText); len(got) > clipText+len("…") {
		t.Fatalf("clip kept %d bytes", len(got))
	}
	b64 := strings.Repeat("QUJD", 400)
	got := string(scrubArgs(json.RawMessage(`{"png":"` + b64 + `","note":"hi"}`)))
	if got != `{"note":"hi","png":"[image]"}` {
		t.Fatalf("scrub = %s", got)
	}
	if got := scrubArgs(json.RawMessage(`"` + strings.Repeat("a b ", 4000) + `"`)); len(got) > clipArgs+16 {
		t.Fatalf("args kept %d bytes", len(got))
	}
}

func TestFakeValue(t *testing.T) {
	cases := []struct{ schema, want string }{
		{
			`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"},"c":{"type":"boolean"},"d":{"type":"array"},"e":{"enum":["x","y"]},"f":{"type":["string","null"]},"g":{"type":"object","properties":{"h":{"type":"number"}}}}}`,
			`{"a":"","b":0,"c":false,"d":[],"e":"x","f":null,"g":{"h":0}}`,
		},
		{`{"type":"array","items":{"type":"string"},"minItems":2}`, `["",""]`},
		{`{"anyOf":[{"type":"boolean"},{"type":"string"}]}`, `false`},
		{`{}`, `null`},
	}
	for _, tc := range cases {
		var s any
		_ = json.Unmarshal([]byte(tc.schema), &s)
		got, _ := json.Marshal(fakeValue(s))
		if string(got) != tc.want {
			t.Errorf("fakeValue(%s) = %s, want %s", tc.schema, got, tc.want)
		}
	}
}

func TestTaskCommands(t *testing.T) {
	dir := t.TempDir()
	act := TaskRequest{Mode: ModeAct, Prompt: "p", MCP: &MCPServer{URL: "http://server:8080/mcp", Token: "mcp-secret-9"}, Tools: []string{"molo_look", "molo_do"}, TimeoutSec: 60, APIKey: "k", MaxBudgetUSD: 0.5}
	cases := []struct {
		name    string
		c       cli
		req     TaskRequest
		has     []string
		hasNot  []string
		env     []string
		inStdin bool
	}{
		{"claude answer", claudeCLI{}, TaskRequest{Mode: ModeAnswer, Prompt: "p"}, []string{"-p", "--tools", "--strict-mcp-config"}, []string{"--mcp-config", "--bare", "--dangerously-skip-permissions", "--max-budget-usd"}, []string{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}, true},
		{"claude act", claudeCLI{}, act, []string{"--mcp-config", "mcp__molo__molo_look,mcp__molo__molo_do", "--max-budget-usd"}, []string{"--bare"}, []string{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "ANTHROPIC_API_KEY=k"}, true},
		{"codex act", codexCLI{}, act, []string{"read-only", `mcp_servers.molo.url="http://server:8080/mcp"`, `mcp_servers.molo.enabled_tools=["molo_look","molo_do"]`, "-"}, []string{"--dangerously-bypass-approvals-and-sandbox"}, []string{"MOLO_MCP_TOKEN=mcp-secret-9", "CODEX_API_KEY=k"}, true},
		{"agy act", agyCLI{}, act, []string{"-p", "p", "60s", "--settings"}, []string{"--dangerously-skip-permissions"}, []string{"GEMINI_API_KEY=k"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := tc.c.taskCmd(tc.req, dir)
			if err != nil {
				t.Fatal(err)
			}
			joined := "\x00" + strings.Join(spec.args, "\x00") + "\x00"
			for _, a := range tc.has {
				if !strings.Contains(joined, "\x00"+a+"\x00") {
					t.Errorf("args %q lack %q", spec.args, a)
				}
			}
			for _, a := range tc.hasNot {
				if strings.Contains(joined, "\x00"+a+"\x00") {
					t.Errorf("args %q have %q", spec.args, a)
				}
			}
			if strings.Join(spec.env, " ") != strings.Join(tc.env, " ") {
				t.Errorf("env = %q, want %q", spec.env, tc.env)
			}
			if (spec.stdin != "") != tc.inStdin {
				t.Errorf("stdin = %q", spec.stdin)
			}
			if strings.Contains(joined, "mcp-secret-9") {
				t.Error("the MCP token is on the command line")
			}
		})
	}
}

func TestAgyLoginCmd(t *testing.T) {
	got := agyCLI{}.loginCmd("/home/o'k/agy")
	want := []string{"script", "-qfec", `'/home/o'\''k/agy' -p 'Reply with OK' --output-format json`, "/dev/null"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("loginCmd = %q", got)
	}
}

func TestAgySettings(t *testing.T) {
	var got struct {
		Permissions struct{ Allow, Deny []string } `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(agySettings(TaskRequest{Mode: ModeAct, Tools: []string{"molo_look", "molo_do"}})), &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Permissions.Allow, []string{"mcp(molo/molo_look)", "mcp(molo/molo_do)"}) {
		t.Errorf("allow = %v", got.Permissions.Allow)
	}
	for _, want := range []string{"command(*)", "write_file(*)", "read_url(*)", "execute_url(*)"} {
		if !slices.Contains(got.Permissions.Deny, want) {
			t.Errorf("deny %v lacks %s", got.Permissions.Deny, want)
		}
	}
	if !slices.ContainsFunc(got.Permissions.Deny, func(d string) bool { return strings.HasSuffix(d, "antigravity-oauth-token)") }) {
		t.Errorf("deny %v lacks the sign-in file", got.Permissions.Deny)
	}
	if err := json.Unmarshal([]byte(agySettings(TaskRequest{Mode: ModeAnswer, Tools: []string{"molo_look"}})), &got); err != nil || len(got.Permissions.Allow) != 0 {
		t.Errorf("answer mode allows %v", got.Permissions.Allow)
	}
}
