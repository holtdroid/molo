// Package runs starts studio scripts in the script host, serves their calls
// against a device and keeps the run journal: status, result and log.
package runs

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/vars"
	"github.com/holtdroid/molo/internal/widgets"
)

const (
	maxLines      = 500
	maxLine       = 1000
	maxNote       = 200
	maxError      = 4000
	maxParams     = 16 << 10
	retention     = 30 * 24 * time.Hour
	StatusQueued  = "queued"
	StatusRun     = "running"
	StatusOK      = "ok"
	StatusError   = "failed"
	StatusSkipped = "skipped"
)

var (
	ErrNotFound = errors.New("runs: no such run")
	ErrInvalid  = errors.New("runs: invalid")
)

// Device is what scripts reach through device.*: internal/mcp's look and do.
type Device interface {
	ScriptDevice(ctx context.Context, ref string) (devices.Device, error)
	ScriptLook(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error)
	ScriptDo(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error)
	ScriptWeb(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error)
}

// Vars resolves the variables, secrets and logins a script names in meta.
type Vars interface {
	Get(ctx context.Context, script, name string) (vars.Value, error)
	Login(ctx context.Context, script, name string) (vars.Login, error)
	Mask(text string) string
}

type Studio interface {
	Bundle(slug, rev string) (studio.Script, string, error)
}

// Widgets is where widget.set and wallet.update write.
type Widgets interface {
	SetData(ctx context.Context, kind, id string, data json.RawMessage, by string) (widgets.Data, error)
	PatchData(ctx context.Context, kind, id string, patch json.RawMessage, by string) (widgets.Data, error)
}

// Notifier takes notify() calls into the owner's Agents inbox.
type Notifier interface {
	Send(ctx context.Context, in notify.Input) (notify.AgentNotification, error)
}

type Options struct {
	DB       *db.DB
	Studio   Studio
	Device   Device
	Activity *activity.Hub
	Leases   *lease.Manager
	Vars     Vars
	Widgets  Widgets
	Notify   Notifier
	Traffic  Traffic
	AI       AI
	Agent    Agent
	Command  func(ctx context.Context) *exec.Cmd
	Now      func() time.Time
	Logger   *slog.Logger
	MaxCalls int
	// OnPrompt is called when a script asks the owner a question.
	OnPrompt func(Prompt)
}

type Line struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind" enum:"log,step"`
	Text   string    `json:"text"`
	Status string    `json:"status,omitempty"`
}

type Stage struct {
	Slug       string          `json:"slug"`
	Depth      int             `json:"depth" doc:"1 for a stage of the run, 2 for a stage of a stage, …"`
	Status     string          `json:"status" enum:"running,ok,failed"`
	Reason     string          `json:"reason,omitempty"`
	Error      string          `json:"error,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	StartedAt  time.Time       `json:"startedAt"`
	FinishedAt *time.Time      `json:"finishedAt,omitempty"`
}

type Run struct {
	ID         string          `json:"id"`
	Slug       string          `json:"slug"`
	Rev        string          `json:"rev"`
	Device     string          `json:"device"`
	StartedBy  string          `json:"startedBy"`
	Schedule   string          `json:"schedule,omitempty" doc:"the schedule that started the run"`
	Status     string          `json:"status" enum:"queued,running,ok,failed,skipped"`
	Reason     string          `json:"reason,omitempty"`
	Error      string          `json:"error,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Log        []Line          `json:"log,omitempty"`
	Stages     []Stage         `json:"stages,omitempty" doc:"stage() calls in the order they started"`
	Traffic    bool            `json:"traffic,omitempty" doc:"the run could read the device's traffic, so its result, log and error are shown only to callers with the traffic capability"`
	StartedAt  time.Time       `json:"startedAt"`
	FinishedAt *time.Time      `json:"finishedAt,omitempty"`
}

type Runner struct {
	opts    Options
	root    context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	live    map[string]*live
	prompts map[string]*pending
}

type live struct {
	mu   sync.Mutex
	run  Run
	done chan struct{}
}

// New marks runs that a previous server left running as failed.
func New(ctx context.Context, opts Options) (*Runner, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Leases == nil {
		opts.Leases = lease.New(lease.Options{Now: opts.Now, Logger: opts.Logger})
	}
	now := opts.Now().UTC()
	if n, err := opts.DB.AbandonScriptRuns(ctx, &now); err != nil {
		return nil, err
	} else if n > 0 {
		opts.Logger.Warn("script runs ended by the restart", "runs", n)
	}
	root, cancel := context.WithCancel(context.Background())
	return &Runner{opts: opts, root: root, cancel: cancel, live: map[string]*live{}, prompts: map[string]*pending{}}, nil
}

// Close cancels every run and waits for them to stop.
func (r *Runner) Close() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.wg.Wait()
}

type StartInput struct {
	Slug   string
	Rev    string
	Params json.RawMessage
	Device string
	Caps   []string
	By     string
	// Token is the MCP token that started the run; its agent's lingering
	// lease lets the run in.
	Token    string
	Priority int
	Schedule string
}

// Start begins a run of the script on one device and returns at once.
func (r *Runner) Start(ctx context.Context, in StartInput) (Run, error) {
	if len(in.Params) == 0 {
		in.Params = json.RawMessage("{}")
	}
	var obj map[string]any
	if len(in.Params) > maxParams || json.Unmarshal(in.Params, &obj) != nil {
		return Run{}, fmt.Errorf("%w: params is a JSON object up to %d bytes", ErrInvalid, maxParams)
	}
	sc, bundle, err := r.opts.Studio.Bundle(in.Slug, in.Rev)
	if err != nil {
		return Run{}, err
	}
	if bundle == "" {
		return Run{}, fmt.Errorf("%w: %s has no bundle; save it again", ErrInvalid, in.Slug)
	}
	dev, err := r.opts.Device.ScriptDevice(ctx, in.Device)
	if err != nil {
		return Run{}, err
	}
	switch st := r.opts.Leases.State(dev.ID); {
	case st.Stopped:
		return Run{}, &lease.Error{Code: lease.CodeStopped}
	case st.Paused && in.Priority > 0 && in.Priority <= lease.PrioritySchedule:
		return Run{}, &lease.Error{Code: lease.CodePaused}
	}
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	run := Run{
		ID: "r_" + hex.EncodeToString(idb), Slug: sc.Slug, Rev: sc.Rev, Device: dev.ID, StartedBy: cmp.Or(in.By, "owner"),
		Schedule: in.Schedule, Status: StatusQueued, StartedAt: r.opts.Now().UTC(),
	}
	timeout := scripthost.DefaultTimeout
	if sc.Meta.Timeout > 0 {
		timeout = time.Duration(sc.Meta.Timeout) * time.Second
	}
	req := lease.Request{
		Kind: lease.KindRun, ID: run.ID, Name: sc.Meta.Name + " · " + run.StartedBy, Token: in.Token, Priority: cmp.Or(in.Priority, lease.PriorityRun), TTL: timeout + time.Minute,
	}
	held, err := r.opts.Leases.Acquire(ctx, dev.ID, req)
	if lease.IsCode(err, lease.CodeStopped) {
		return Run{}, err
	}
	if held != nil {
		run.Status = StatusRun
	}
	r.mu.Lock()
	if r.root.Err() != nil {
		r.mu.Unlock()
		if held != nil {
			held.Release()
		}
		return Run{}, errors.New("runs: the server is stopping")
	}
	l := &live{run: run, done: make(chan struct{})}
	r.live[run.ID] = l
	r.wg.Add(1)
	r.mu.Unlock()
	if err := r.opts.DB.CreateScriptRun(ctx, db.CreateScriptRunParams{
		ID: run.ID, Slug: run.Slug, Rev: run.Rev, DeviceID: run.Device, StartedBy: run.StartedBy, Status: run.Status, StartedAt: run.StartedAt,
		Schedule: run.Schedule,
	}); err != nil {
		if held != nil {
			held.Release()
		}
		r.release(run)
		r.wg.Done()
		return Run{}, err
	}
	caps := needs(sc.Meta.Needs, in.Caps)
	maxWait := lease.DefaultMaxWait
	if sc.Meta.MaxWait > 0 {
		maxWait = time.Duration(sc.Meta.MaxWait) * time.Second
	}
	go func() {
		defer r.wg.Done()
		if held == nil {
			req.Wait = maxWait
			if held = r.wait(l, req); held == nil {
				return
			}
		}
		defer held.Release()
		r.execute(l, held, bundle, in.Params, caps, in.Caps == nil || slices.Contains(in.Caps, "wallet"), sc.Meta, timeout)
	}()
	return run, nil
}

// wait keeps a queued run in the device's queue until it gets the device,
// or ends it as skipped.
func (r *Runner) wait(l *live, req lease.Request) *lease.Lease {
	run := l.snapshot()
	actor := activity.Actor{Kind: activity.ActorScript, Name: run.Slug + " · " + run.StartedBy}
	held, err := r.opts.Leases.Acquire(r.root, run.Device, req)
	if err == nil {
		l.mu.Lock()
		l.run.Status = StatusRun
		l.mu.Unlock()
		if err := r.opts.DB.StartScriptRun(context.WithoutCancel(r.root), run.ID); err != nil {
			r.opts.Logger.Error("script run not saved", "run", run.ID, "err", err)
		}
		return held
	}
	status, reason, text := StatusSkipped, "device busy", "skipped: device busy after waiting "+req.Wait.String()
	switch {
	case lease.IsCode(err, lease.CodeStopped):
		status, reason, text = StatusError, lease.CodeStopped, "the owner stopped scripts on this device"
	case r.root.Err() != nil:
		status, reason, text = StatusError, scripthost.ReasonCanceled, "the server stopped while the run waited for the device"
	}
	r.finish(l, actor, run.Slug, status, reason, text)
	return nil
}

func (r *Runner) finish(l *live, actor activity.Actor, name, status, reason, text string) {
	finished := r.opts.Now().UTC()
	l.mu.Lock()
	l.run.Status, l.run.Reason, l.run.Error, l.run.FinishedAt = status, reason, text, &finished
	run := l.run
	l.mu.Unlock()
	if err := r.opts.DB.FinishScriptRun(context.WithoutCancel(r.root), db.FinishScriptRunParams{
		Status: run.Status, Reason: run.Reason, Error: run.Error, Log: "[]", Stages: "[]", FinishedAt: &finished, ID: run.ID,
	}); err != nil {
		r.opts.Logger.Error("script run not saved", "run", run.ID, "err", err)
	}
	r.publish(activity.Event{Device: run.Device, Actor: actor, Type: activity.TypeCall, Tool: "script", Action: run.Slug, Task: name, Status: activity.StatusFailed, Error: text})
	r.opts.Logger.Info("script.run", "run", run.ID, "slug", run.Slug, "device", run.Device, "status", run.Status, "reason", run.Reason)
	r.release(run)
	close(l.done)
}

func needs(declared, granted []string) []string {
	var out []string
	for _, c := range declared {
		if granted == nil || slices.Contains(granted, c) {
			out = append(out, c)
		}
	}
	return out
}

func (r *Runner) release(run Run) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.live, run.ID)
}

func (r *Runner) execute(l *live, held *lease.Lease, bundle string, params json.RawMessage, caps []string, wallet bool, meta studio.Meta, timeout time.Duration) {
	run := l.snapshot()
	name := meta.Name
	actor := activity.Actor{Kind: activity.ActorScript, Name: run.Slug + " · " + run.StartedBy}
	r.publish(activity.Event{Device: run.Device, Actor: actor, Type: activity.TypeCall, Tool: "script", Action: run.Slug, Task: name, Status: activity.StatusRunning})
	if slices.Contains(caps, "traffic") {
		l.mu.Lock()
		l.run.Traffic = true
		l.mu.Unlock()
	}
	tr, closeTraffic := r.openTraffic(r.root, run.Device, "script · "+run.Slug+" · "+run.ID, caps, timeout)
	b := &backend{r: r, l: l, lease: held, slug: run.Slug, actor: actor, caps: caps, wallet: wallet, meta: meta, whys: map[float64]string{}, masker: vars.NewMasker(nil), tr: tr, taint: &taint{}}
	res := scripthost.Run(r.root, scripthost.Options{
		Command: r.opts.Command, Bundle: bundle, Params: params, Timeout: timeout, MaxCalls: r.opts.MaxCalls, Backend: b,
	})
	closeTraffic()
	held.Release()
	finished := r.opts.Now().UTC()
	l.mu.Lock()
	l.run.Status, l.run.Reason, l.run.Error, l.run.Result, l.run.FinishedAt = StatusOK, res.Reason, clip(b.mask(res.Error), maxError), b.maskJSON(res.Value), &finished
	if res.Error != "" || res.Reason != "" {
		l.run.Status = StatusError
	}
	run = l.run
	logJSON, _ := json.Marshal(run.Log)
	stagesJSON := []byte("[]")
	if len(run.Stages) > 0 {
		stagesJSON, _ = json.Marshal(run.Stages)
	}
	l.mu.Unlock()

	ctx := context.WithoutCancel(r.root)
	if err := r.opts.DB.FinishScriptRun(ctx, db.FinishScriptRunParams{
		Status: run.Status, Reason: run.Reason, Error: run.Error, Result: string(run.Result), Log: string(logJSON), Stages: string(stagesJSON),
		Traffic: run.Traffic, FinishedAt: &finished, ID: run.ID,
	}); err != nil {
		r.opts.Logger.Error("script run not saved", "run", run.ID, "err", err)
	}
	if err := r.opts.DB.PruneScriptRuns(ctx, finished.Add(-retention)); err != nil {
		r.opts.Logger.Warn("script runs not pruned", "err", err)
	}
	status := activity.StatusOK
	if run.Status == StatusError {
		status = activity.StatusFailed
	}
	shown := run.Error
	if run.Traffic && shown != "" {
		shown = HiddenError
	}
	r.publish(activity.Event{
		Device: run.Device, Actor: actor, Type: activity.TypeCall, Tool: "script", Action: run.Slug, Task: name, Status: status,
		Error: shown, MS: finished.Sub(run.StartedAt).Milliseconds(),
	})
	r.opts.Logger.Info("script.run", "run", run.ID, "slug", run.Slug, "rev", run.Rev, "device", run.Device, "status", run.Status, "reason", run.Reason)
	r.release(run)
	close(l.done)
}

func (r *Runner) publish(e activity.Event) {
	if r.opts.Activity != nil {
		r.opts.Activity.Publish(e)
	}
}

// Get is a run, live or from the journal.
func (r *Runner) Get(ctx context.Context, id string) (Run, error) {
	r.mu.Lock()
	l := r.live[id]
	r.mu.Unlock()
	if l != nil {
		return l.snapshot(), nil
	}
	row, err := r.opts.DB.GetScriptRun(ctx, id)
	if db.IsNotFound(err) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return fromRow(row), nil
}

// Wait returns the run once it finishes or after d, whichever is first.
func (r *Runner) Wait(ctx context.Context, id string, d time.Duration) (Run, error) {
	r.mu.Lock()
	l := r.live[id]
	r.mu.Unlock()
	if l != nil {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-l.done:
		case <-t.C:
		case <-ctx.Done():
		}
	}
	return r.Get(ctx, id)
}

// List is the newest runs of a script, without their logs.
func (r *Runner) List(ctx context.Context, slug string, limit int) ([]Run, error) {
	rows, err := r.opts.DB.ListScriptRuns(ctx, db.ListScriptRunsParams{Slug: slug, Limit: int64(cmp.Or(limit, 10))})
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(rows))
	for _, row := range rows {
		run, err := r.Get(ctx, row.ID)
		if err != nil {
			run = fromRow(row)
		}
		run.Log = nil
		out = append(out, run)
	}
	return out, nil
}

// HiddenError stands for the error of a run that could read traffic where
// callers without the traffic capability see it.
const HiddenError = "the run failed; its error may quote the device's traffic, so it is in the run's log for the owner and tokens with the traffic capability"

// Redacted is the run without what it may have copied from the device's
// traffic, for callers without the traffic capability.
func (run Run) Redacted() Run {
	if !run.Traffic {
		return run
	}
	run.Result, run.Log = nil, nil
	if run.Error != "" {
		run.Error = HiddenError
	}
	return run
}

func (l *live) snapshot() Run {
	l.mu.Lock()
	defer l.mu.Unlock()
	run := l.run
	run.Log = slices.Clone(l.run.Log)
	run.Stages = slices.Clone(l.run.Stages)
	return run
}

func (l *live) line(at time.Time, kind, text, status string) {
	text = clip(text, maxLine)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.run.Log) >= maxLines {
		l.run.Log = slices.Delete(l.run.Log, 0, 1)
	}
	l.run.Log = append(l.run.Log, Line{At: at, Kind: kind, Text: text, Status: status})
}

func fromRow(row db.ScriptRun) Run {
	run := Run{
		ID: row.ID, Slug: row.Slug, Rev: row.Rev, Device: row.DeviceID, StartedBy: row.StartedBy, Schedule: row.Schedule, Status: row.Status,
		Reason: row.Reason, Error: row.Error, StartedAt: row.StartedAt.UTC(), FinishedAt: row.FinishedAt, Traffic: row.Traffic,
	}
	_ = json.Unmarshal([]byte(row.Stages), &run.Stages)
	if row.Result != "" {
		run.Result = json.RawMessage(row.Result)
	}
	_ = json.Unmarshal([]byte(row.Log), &run.Log)
	return run
}

type backend struct {
	r      *Runner
	l      *live
	lease  *lease.Lease
	slug   string
	level  int
	chain  []string
	prefix string
	depth  int
	atomic float64
	actor  activity.Actor
	caps   []string
	wallet bool
	meta   studio.Meta
	mu     sync.Mutex
	steps  int
	whys   map[float64]string
	values []string
	masker *vars.Masker
	tr     *trafficRun
	taint  *taint
}

func (b *backend) Call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	now := b.r.opts.Now().UTC()
	device := b.l.run.Device
	switch method {
	case "log":
		var p struct{ Text string }
		_ = json.Unmarshal(raw, &p)
		b.l.line(now, "log", b.prefix+b.mask(p.Text), "")
		return nil, nil
	case "step.begin":
		var p struct {
			Why    string
			Atomic bool
		}
		_ = json.Unmarshal(raw, &p)
		if err := b.gate(ctx); err != nil {
			return nil, err
		}
		p.Why = b.mask(p.Why)
		b.mu.Lock()
		b.depth++
		b.steps++
		n := b.steps
		if p.Atomic && b.atomic == 0 {
			b.atomic = float64(n)
			b.lease.Atomic(true)
		}
		b.whys[float64(n)] = clip(p.Why, maxLine)
		b.mu.Unlock()
		b.l.line(now, "step", b.prefix+p.Why, StatusRun)
		b.r.publish(activity.Event{Device: device, Actor: b.actor, Type: activity.TypeStep, Note: clip(p.Why, maxNote), Step: &activity.Step{Index: n, Kind: "step"}, Status: activity.StatusRunning})
		return n, nil
	case "step.end":
		var p struct {
			ID     float64
			Status string
			Error  string
		}
		_ = json.Unmarshal(raw, &p)
		p.Error = clip(b.mask(p.Error), maxLine)
		b.mu.Lock()
		why := b.whys[p.ID]
		b.depth = max(b.depth-1, 0)
		if b.atomic == p.ID {
			b.atomic = 0
			b.lease.Atomic(false)
		}
		b.mu.Unlock()
		text := why
		status := activity.StatusOK
		switch p.Status {
		case "skipped":
			text += " (already done)"
		case "failed":
			text += ": " + p.Error
			status = activity.StatusFailed
		}
		b.l.line(now, "step", b.prefix+text, p.Status)
		b.r.publish(activity.Event{Device: device, Actor: b.actor, Type: activity.TypeStep, Note: clip(why, maxNote), Step: &activity.Step{Index: int(p.ID), Kind: "step"}, Status: status, Error: p.Error})
		return nil, nil
	case "device.look":
		if !slices.Contains(b.caps, "screen") {
			return nil, errors.New(`device.look needs "screen" in meta.needs`)
		}
		return b.masked(b.device(ctx, func(ctx context.Context) (any, error) { return b.r.opts.Device.ScriptLook(ctx, b.actor, device, raw) }))
	case "device.do":
		if !slices.Contains(b.caps, "input") {
			return nil, errors.New(`device.do needs "input" in meta.needs`)
		}
		if err := b.webDo(raw, false); err != nil {
			return nil, err
		}
		if err := b.checkTaint("device.do", raw); err != nil {
			return nil, err
		}
		raw, err := b.typeSecrets(ctx, raw)
		if err != nil {
			return nil, err
		}
		b.markTraffic(ctx, device)
		return b.masked(b.device(ctx, func(ctx context.Context) (any, error) { return b.r.opts.Device.ScriptDo(ctx, b.actor, device, raw) }))
	case "vars.get":
		return b.varsGet(ctx, raw)
	case "stage":
		return b.stage(ctx, raw)
	case "notify":
		return b.notify(ctx, raw)
	case "login.info":
		var p struct{ Entry string }
		_ = json.Unmarshal(raw, &p)
		l, err := b.login(ctx, p.Entry)
		if err != nil {
			return nil, err
		}
		return l.Meta(), nil
	case "login.fill":
		if !slices.Contains(b.caps, "input") {
			return nil, errors.New(`login.fill needs "input" in meta.needs`)
		}
		return b.loginFill(ctx, device, raw)
	case "widget.set", "wallet.update":
		return b.widgetData(ctx, method, raw)
	case "owner.ask":
		return b.ask(ctx, raw)
	case "ai":
		return b.ai(ctx, raw)
	case "agent.ask", "agent.task", "agent.wait", "agent.clarify":
		return b.agentCall(ctx, method, raw)
	case "traffic.mark", "traffic.flows", "traffic.wait", "traffic.get":
		return b.traffic(ctx, method, raw)
	case "web.look":
		raw, err := b.webLook(raw)
		if err != nil {
			return nil, err
		}
		return b.masked(b.device(ctx, func(ctx context.Context) (any, error) { return b.r.opts.Device.ScriptWeb(ctx, b.actor, device, raw) }))
	case "web.do":
		if !slices.Contains(b.caps, "web") || !slices.Contains(b.caps, "input") {
			return nil, errors.New(`web actions need "web" and "input" in meta.needs`)
		}
		if err := b.webDo(raw, true); err != nil {
			return nil, err
		}
		if err := b.checkTaint("web", raw); err != nil {
			return nil, err
		}
		raw, err := b.typeSecrets(ctx, raw)
		if err != nil {
			return nil, err
		}
		b.markTraffic(ctx, device)
		return b.masked(b.device(ctx, func(ctx context.Context) (any, error) { return b.r.opts.Device.ScriptDo(ctx, b.actor, device, raw) }))
	}
	return nil, fmt.Errorf("unknown call %q", method)
}

func (b *backend) widgetData(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	if b.r.opts.Widgets == nil {
		return nil, fmt.Errorf("%s: widgets are not available on this server", method)
	}
	if method == "wallet.update" && !b.wallet {
		return nil, errors.New("wallet.update: the token that started this run lacks the wallet capability")
	}
	var p struct {
		ID    string          `json:"id"`
		Data  json.RawMessage `json:"data"`
		Patch json.RawMessage `json:"patch"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	by := b.actor.Name
	var err error
	if method == "widget.set" {
		_, err = b.r.opts.Widgets.SetData(ctx, widgets.DocWidget, p.ID, b.maskJSON(p.Data), by)
	} else {
		_, err = b.r.opts.Widgets.PatchData(ctx, widgets.DocWallet, p.ID, b.maskJSON(p.Patch), by)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	b.l.line(b.r.opts.Now().UTC(), "log", b.prefix+method+" "+p.ID, "")
	return nil, nil
}

// errPreempted makes step() start over from done(): its message prefix is
// what the step binding looks for.
var errPreempted = errors.New("preempted: another executor used the device; the step starts over from done()")

// gate is the call boundary: the run gives the device up when someone with a
// higher priority waits or the owner paused or took it, and waits for it back.
func (b *backend) gate(ctx context.Context) error {
	waited, err := b.lease.Yield(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	inStep := b.depth > 0
	if waited && b.atomic != 0 {
		b.lease.Atomic(true)
	}
	b.mu.Unlock()
	if waited && inStep {
		return errPreempted
	}
	return nil
}

func (b *backend) device(ctx context.Context, call func(context.Context) (any, error)) (any, error) {
	if err := b.gate(ctx); err != nil {
		return nil, err
	}
	v, err := call(lease.With(ctx, b.lease))
	if err != nil && b.lease.Held() != nil {
		if gerr := b.gate(ctx); gerr != nil {
			return nil, gerr
		}
		b.mu.Lock()
		inStep := b.depth > 0
		b.mu.Unlock()
		if inStep {
			return nil, errPreempted
		}
	}
	return v, err
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
