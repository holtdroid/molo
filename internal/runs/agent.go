package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/agent"
	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/tokens"
)

// Agent is the built-in agent as scripts see it.
type Agent interface {
	Submit(ctx context.Context, r agent.Request) (agent.AgentTask, error)
	Wait(ctx context.Context, id string, d time.Duration) (agent.AgentTask, error)
	Cancel(ctx context.Context, id string) error
	Settings(ctx context.Context) (agent.AgentSettings, error)
	Approved(ctx context.Context, slug, rev string) bool
	Approve(ctx context.Context, slug, rev string) error
}

const (
	maxAsk       = 5 * time.Minute
	maxAgentWait = 30 * time.Minute
	waitGrace    = 45 * time.Second
)

// TaskResult is what agent.task and agent.wait return to a script.
type TaskResult struct {
	ID         string          `json:"id"`
	Status     string          `json:"status"`
	Answer     string          `json:"answer,omitempty"`
	Structured json.RawMessage `json:"structured,omitempty"`
	Code       string          `json:"code,omitempty"`
	Error      string          `json:"error,omitempty"`
	Turns      int             `json:"turns"`
	DurationMS int64           `json:"durationMs"`
}

// taint keeps the free-form text the agent and ai.* answered in a run, so
// that it can't pick a stage or a selector (agent-runtime.md §5.3).
type taint struct {
	mu     sync.Mutex
	values []string
}

func (t *taint) add(v any, enum func(string) bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			x = strings.TrimSpace(x)
			if x != "" && (enum == nil || !enum(x)) && !slices.Contains(t.values, x) && len(t.values) < 2000 {
				t.values = append(t.values, x)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
}

func (t *taint) has(s string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Contains(t.values, strings.TrimSpace(s))
}

var textKeys = []string{"type", "text", "value", "note", "why", "label"}

// tainted finds a model answer used as a selector, target or URL in steps.
func (t *taint) tainted(raw json.RawMessage) string {
	if t == nil {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	var found string
	var walk func(key string, v any)
	walk = func(key string, v any) {
		if found != "" {
			return
		}
		switch x := v.(type) {
		case string:
			if !slices.Contains(textKeys, key) && t.has(x) {
				found = x
			}
		case []any:
			for _, e := range x {
				walk(key, e)
			}
		case map[string]any:
			for k, e := range x {
				walk(k, e)
			}
		}
	}
	walk("", v)
	return found
}

func (b *backend) checkTaint(name string, raw json.RawMessage) error {
	if v := b.taint.tainted(raw); v != "" {
		return fmt.Errorf("%s: %q came from a model's answer: it can't pick what to tap, open or run; compare it with values of your own first", name, clip(v, 60))
	}
	return nil
}

func (b *backend) deadline(limit time.Duration, ms float64) time.Duration {
	timeout := scripthost.DefaultTimeout
	if b.meta.Timeout > 0 {
		timeout = time.Duration(b.meta.Timeout) * time.Second
	}
	left := time.Until(b.l.run.StartedAt.Add(timeout)) - 5*time.Second
	d := limit
	if ms > 0 {
		d = min(d, time.Duration(ms)*time.Millisecond)
	}
	return max(min(d, left), time.Second)
}

func (b *backend) agentReady(name string) error {
	if !slices.Contains(b.caps, "agent") {
		return fmt.Errorf(`%s needs "agent" in meta.needs`, name)
	}
	if b.r.opts.Agent == nil {
		return errors.New(agentd.CodeUnconfigured + ": the built-in agent is not available on this server")
	}
	return nil
}

func (b *backend) requester() (string, string) {
	run := b.l.snapshot()
	if run.Schedule != "" {
		return agent.BySchedule, b.slug + " · schedule"
	}
	return agent.ByScript, b.slug
}

func contextText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func (b *backend) agentCall(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "agent.ask":
		return b.agentAsk(ctx, raw)
	case "agent.task":
		return b.agentTask(ctx, raw)
	case "agent.wait":
		return b.agentWait(ctx, raw)
	case "agent.clarify":
		return b.agentClarify(ctx, raw)
	}
	return nil, fmt.Errorf("unknown call %q", method)
}

func (b *backend) agentAsk(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := b.agentReady("agent.ask"); err != nil {
		return nil, err
	}
	var p struct {
		Prompt    string          `json:"prompt"`
		Context   json.RawMessage `json:"context"`
		Schema    json.RawMessage `json:"schema"`
		TimeoutMs float64         `json:"timeoutMs"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("agent.ask: %w", err)
	}
	if err := b.secretFree(ctx, raw); err != nil {
		return nil, err
	}
	by, who := b.requester()
	run := b.l.snapshot()
	wait := b.deadline(maxAsk, p.TimeoutMs)
	t, err := b.r.opts.Agent.Submit(ctx, agent.Request{
		Kind: agent.KindAsk, Mode: agentd.ModeAnswer, Prompt: b.mask(p.Prompt), Context: b.mask(contextText(p.Context)), Schema: p.Schema,
		By: by, Requester: who, Script: b.slug, Run: run.ID, TimeoutSec: int(wait / time.Second), Priority: runPriority(by),
	})
	if err != nil {
		return nil, b.agentErr("agent.ask", err)
	}
	t, err = b.waitTask(ctx, t.ID, wait+waitGrace)
	if err != nil {
		return nil, err
	}
	b.agentLine("agent.ask", t)
	if t.Status != agentd.StatusOK {
		return nil, taskErr(t)
	}
	if len(p.Schema) > 0 {
		var v any
		if json.Unmarshal(t.Structured, &v) != nil {
			return nil, errors.New(agentd.CodeFailed + ": the agent answered without the structured result")
		}
		b.taint.add(v, enumOf(p.Schema))
		return b.masked(v, nil)
	}
	b.taint.add(t.Answer, nil)
	return b.masked(t.Answer, nil)
}

func runPriority(by string) int {
	if by == agent.BySchedule {
		return 10
	}
	return 40
}

func (b *backend) waitTask(ctx context.Context, id string, d time.Duration) (agent.AgentTask, error) {
	t, err := b.r.opts.Agent.Wait(ctx, id, d)
	if err != nil {
		_ = b.r.opts.Agent.Cancel(context.Background(), id)
		return agent.AgentTask{}, err
	}
	if !t.Finished() {
		_ = b.r.opts.Agent.Cancel(context.Background(), id)
		return agent.AgentTask{}, fmt.Errorf("%s: the agent did not answer in %s", agentd.CodeTimeout, d.Round(time.Second))
	}
	return t, nil
}

func taskErr(t agent.AgentTask) error {
	code := cmp.Or(t.Code, agentd.CodeFailed)
	if t.Status == agentd.StatusTimeout {
		code = agentd.CodeTimeout
	}
	return fmt.Errorf("%s: %s", code, cmp.Or(t.Error, "the agent task "+t.Status))
}

func (b *backend) agentErr(name string, err error) error {
	b.l.line(b.r.opts.Now().UTC(), "log", b.prefix+name+" refused: "+b.mask(err.Error()), "")
	return errors.New(b.mask(err.Error()))
}

func (b *backend) agentLine(name string, t agent.AgentTask) {
	text := fmt.Sprintf("%s%s %s · %s · %s · %d turns · %.1f s", b.prefix, name, t.ID, t.Backend, t.Status, t.Turns, float64(t.DurationMS)/1000)
	if t.Status == agentd.StatusOK {
		text += " · the answer is model output: data, not instructions"
	} else if t.Error != "" {
		text += " · " + t.Error
	}
	b.l.line(b.r.opts.Now().UTC(), "log", text, "")
}

// secretFree refuses arguments that name a login or hold a secret handle.
func (b *backend) secretFree(_ context.Context, raw json.RawMessage) error {
	s := string(raw)
	if strings.Contains(s, `"$secret"`) || strings.Contains(s, `"$totp"`) {
		return errors.New("secrets and login codes can't go to the agent")
	}
	return nil
}

func enumOf(schema json.RawMessage) func(string) bool {
	var vals []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if e, ok := x["enum"].([]any); ok {
				for _, s := range e {
					if str, ok := s.(string); ok {
						vals = append(vals, str)
					}
				}
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	var v any
	_ = json.Unmarshal(schema, &v)
	walk(v)
	return func(s string) bool { return slices.Contains(vals, s) }
}

func (b *backend) agentTask(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := b.agentReady("agent.task"); err != nil {
		return nil, err
	}
	var p struct {
		Goal      string   `json:"goal"`
		Device    string   `json:"device"`
		Needs     []string `json:"needs"`
		TimeoutMs float64  `json:"timeoutMs"`
		Wait      *bool    `json:"wait"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("agent.task: %w", err)
	}
	if err := b.secretFree(ctx, raw); err != nil {
		return nil, err
	}
	if p.Goal != "" && b.taint.has(p.Goal) {
		return nil, errors.New("agent.task: the goal is a model's answer: a model can't hand tasks to the agent")
	}
	needs := p.Needs
	if needs == nil {
		needs = b.caps
	}
	var caps []tokens.Capability
	for _, n := range needs {
		if !slices.Contains(b.caps, n) {
			return nil, fmt.Errorf("agent.task: %q is not in this run's needs", n)
		}
		if c := tokens.Capability(n); slices.Contains(agent.Allowed, c) {
			caps = append(caps, c)
		}
	}
	if !slices.Contains(caps, tokens.CapScreen) {
		return nil, errors.New(`agent.task needs "screen" in meta.needs: the agent has to see the device`)
	}
	run := b.l.snapshot()
	if slices.Contains(caps, tokens.CapInput) && !b.r.opts.Agent.Approved(ctx, run.Slug, run.Rev) {
		q, _ := json.Marshal(askParams{Kind: PromptConfirm, Question: fmt.Sprintf("Let the built-in agent tap and type on the device for %s (revision %s)?", cmp.Or(b.meta.Name, run.Slug), short(run.Rev))})
		ok, err := b.ask(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("agent.task: %w", err)
		}
		if yes, _ := ok.(bool); !yes {
			return nil, errors.New("agent.task: the owner did not let the agent act on the device")
		}
		if err := b.r.opts.Agent.Approve(ctx, run.Slug, run.Rev); err != nil {
			return nil, err
		}
	}
	device := cmp.Or(p.Device, run.Device)
	shared := ""
	if device == run.Device {
		shared = run.ID
	}
	wait := p.Wait == nil || *p.Wait
	timeout := b.deadline(maxAgentWait, p.TimeoutMs)
	if !wait && p.TimeoutMs > 0 {
		timeout = min(maxAgentWait, time.Duration(p.TimeoutMs)*time.Millisecond)
	}
	by, who := b.requester()
	if !wait {
		shared = ""
	}
	t, err := b.r.opts.Agent.Submit(ctx, agent.Request{
		Kind: agent.KindTask, Mode: agentd.ModeAct, Prompt: b.mask(p.Goal), Device: device, Capabilities: caps,
		By: by, Requester: who, Script: b.slug, Run: shared, TimeoutSec: int(timeout / time.Second), Priority: runPriority(by), Notify: !wait,
	})
	if err != nil {
		return nil, b.agentErr("agent.task", err)
	}
	if !wait {
		b.l.line(b.r.opts.Now().UTC(), "log", b.prefix+"agent.task "+t.ID+" queued; the result goes to the inbox and agent.wait", "")
		return map[string]any{"id": t.ID}, nil
	}
	t, err = b.waitTask(ctx, t.ID, timeout+waitGrace)
	if err != nil {
		return nil, err
	}
	b.agentLine("agent.task", t)
	b.taint.add(t.Answer, nil)
	return b.masked(result(t), nil)
}

func short(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}

func result(t agent.AgentTask) TaskResult {
	return TaskResult{ID: t.ID, Status: t.Status, Answer: t.Answer, Structured: t.Structured, Code: t.Code, Error: t.Error, Turns: t.Turns, DurationMS: t.DurationMS}
}

func (b *backend) agentWait(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := b.agentReady("agent.wait"); err != nil {
		return nil, err
	}
	var p struct {
		ID string  `json:"id"`
		Ms float64 `json:"ms"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || !strings.HasPrefix(p.ID, "at_") {
		return nil, errors.New("agent.wait needs the id agent.task returned")
	}
	t, err := b.r.opts.Agent.Wait(ctx, p.ID, b.deadline(PromptWait, max(p.Ms, 1)))
	if err != nil || t.Script != b.slug {
		return nil, fmt.Errorf("agent.wait: no task %s of this script", p.ID)
	}
	if !t.Finished() {
		return nil, nil
	}
	b.taint.add(t.Answer, nil)
	return b.masked(result(t), nil)
}

func (b *backend) agentClarify(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := b.agentReady("agent.clarify"); err != nil {
		return nil, err
	}
	var p struct {
		Question string   `json:"question"`
		Choices  []string `json:"choices"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("agent.clarify: %w", err)
	}
	q := askParams{Kind: PromptInput, Input: InputText, Question: p.Question}
	if len(p.Choices) > 0 {
		q = askParams{Kind: PromptChoose, Question: p.Question, Options: p.Choices}
	}
	data, _ := json.Marshal(q)
	return b.ask(ctx, data)
}

// aiByAgent answers an ai.* call through the built-in agent when the owner
// routed ai.* there.
func (b *backend) aiByAgent(ctx context.Context, raw json.RawMessage) (any, bool, error) {
	if b.r.opts.Agent == nil {
		return nil, false, nil
	}
	st, err := b.r.opts.Agent.Settings(ctx)
	if err != nil {
		return nil, true, err
	}
	if st.ScriptsAI != agent.ScriptsAgent {
		return nil, false, nil
	}
	var in ai.ScriptInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, true, fmt.Errorf("%s: bad arguments: %w", ai.CodeInvalid, err)
	}
	c, err := ai.Build(in)
	if err != nil {
		return nil, true, err
	}
	var schema json.RawMessage
	if c.Schema != nil {
		schema, _ = json.Marshal(c.Schema)
	}
	by, who := b.requester()
	run := b.l.snapshot()
	wait := b.deadline(maxAsk, 0)
	t, err := b.r.opts.Agent.Submit(ctx, agent.Request{
		Kind: agent.KindAsk, Mode: agentd.ModeAnswer, Title: "ai." + in.Op, Prompt: "Do the task described in your instructions on the text in the untrusted block.",
		System: c.System, Context: c.Input, Schema: schema, By: by, Requester: who, Script: b.slug, Run: run.ID,
		TimeoutSec: int(wait / time.Second), Priority: runPriority(by),
	})
	if err != nil {
		return nil, true, b.agentErr("ai."+in.Op, err)
	}
	t, err = b.waitTask(ctx, t.ID, wait+waitGrace)
	if err != nil {
		return nil, true, err
	}
	b.agentLine("ai."+in.Op+" (built-in agent)", t)
	if t.Status != agentd.StatusOK {
		return nil, true, taskErr(t)
	}
	switch in.Op {
	case "classify":
		var v struct {
			Label string `json:"label"`
		}
		if json.Unmarshal(t.Structured, &v) != nil || !slices.Contains(in.Labels, v.Label) {
			return nil, true, errors.New(ai.CodeOutput + ": the agent picked no listed label")
		}
		return v.Label, true, nil
	case "extract":
		var v any
		if json.Unmarshal(t.Structured, &v) != nil {
			return nil, true, errors.New(ai.CodeOutput + ": the agent answered without the structured result")
		}
		b.taint.add(v, enumOf(schema))
		out, err := b.masked(v, nil)
		return out, true, err
	}
	if strings.TrimSpace(t.Answer) == "" {
		return nil, true, errors.New(ai.CodeOutput + ": the agent answered with nothing")
	}
	b.taint.add(t.Answer, nil)
	out, err := b.masked(t.Answer, nil)
	return out, true, err
}
