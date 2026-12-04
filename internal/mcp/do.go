package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/mcpfmt"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
)

const (
	maxSteps       = 25
	defaultTimeout = 30 * time.Second
	resolveTimeout = 5 * time.Second
	waitTimeout    = 10 * time.Second
	maxWait        = 10 * time.Second
	defaultQueue   = 10 * time.Second
	maxQueue       = 30 * time.Second
	defaultHold    = 700
	defaultSwipeMS = 300
)

var verbs = []string{"tap", "long_press", "swipe", "type", "key", "back", "home", "recents", "launch", "open_url", "wait_for", "confirm", "web", "camera"}

var aliases = map[string]string{"open": "open", "wait": "wait_for"}

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

var deviceKeys = map[string]contract.DeviceAction{
	"back": contract.DeviceBack, "home": contract.DeviceHome, "recents": contract.DeviceRecents,
	"notifications": contract.DeviceNotifications, "quick-settings": contract.DeviceQuickSettings,
	"lock": contract.DeviceLock, "unlock": contract.DeviceUnlock, "volume-up": contract.DeviceVolumeUp,
	"volume-down": contract.DeviceVolumeDown, "mute": contract.DeviceMute, "rotate": contract.DeviceRotateRight,
	"rotate-left": contract.DeviceRotateLeft, "rotate-right": contract.DeviceRotateRight,
}

var inputKeys = map[string]string{"backspace": "DEL", "delete": "DEL", "esc": "ESCAPE"}

type target struct {
	sels  []Selector
	point *[2]int
}

func (t target) String() string {
	if t.point != nil {
		return fmt.Sprintf("at=%d,%d", t.point[0], t.point[1])
	}
	var parts []string
	for _, s := range t.sels {
		parts = append(parts, s.String())
	}
	return strings.Join(parts, " | ")
}

type step struct {
	verb     string
	target   target
	into     *target
	from, to *target
	text     string
	dir      string
	distance float64
	count    int
	holdMS   int
	ms       int
	gone     bool
	submit   bool
	note     string
	optional bool
	timeout  time.Duration
	web      *webStep
	camera   *cameraFeed
}

var commonKeys = []string{"note", "optional", "timeoutMs"}

var stepOptions = map[string][]string{
	"tap":        {"count", "holdMs"},
	"long_press": {"holdMs"},
	"swipe":      {"ms", "holdMs", "on", "distance"},
	"type":       {"into", "submit"},
	"wait_for":   {"gone"},
	"web":        webKeys,
}

func parseSteps(raw []map[string]any) ([]step, error) {
	if len(raw) == 0 || len(raw) > maxSteps {
		return nil, fmt.Errorf("steps: 1 to %d steps", maxSteps)
	}
	out := make([]step, 0, len(raw))
	for i, m := range raw {
		st, err := parseStep(m)
		if err != nil {
			return nil, fmt.Errorf("step %d: %w (molo_help steps)", i+1, err)
		}
		out = append(out, st)
	}
	return out, nil
}

func parseStep(m map[string]any) (step, error) {
	var st step
	if _, ok := m["web"]; ok {
		st.verb = "web"
	}
	for k := range m {
		if st.verb == "web" {
			break
		}
		v := k
		if a, ok := aliases[k]; ok {
			v = a
		}
		if slices.Contains(verbs, v) || v == "open" {
			if st.verb != "" {
				return st, fmt.Errorf("one verb per step, got %s and %s", st.verb, k)
			}
			st.verb = v
		}
	}
	if st.verb == "" {
		return st, fmt.Errorf("no verb; verbs: %s", strings.Join(verbs, ", "))
	}
	key := st.verb
	for _, k := range []string{"open", "wait"} {
		if _, ok := m[k]; ok {
			key = k
		}
	}
	for k := range m {
		if k != key && !slices.Contains(commonKeys, k) && !slices.Contains(stepOptions[st.verb], k) {
			return st, fmt.Errorf("%s does not take %q", st.verb, k)
		}
	}
	v := m[key]
	st.note = clip(str(m["note"]), maxNote)
	st.optional, _ = m["optional"].(bool)
	if ms, ok := num(m["timeoutMs"]); ok {
		st.timeout = time.Duration(min(max(ms, 0), 50000)) * time.Millisecond
	}
	var err error
	switch st.verb {
	case "tap", "long_press":
		if st.target, err = parseTarget(v); err != nil {
			return st, err
		}
		st.count = 1
		if n, ok := num(m["count"]); ok {
			st.count = min(max(n, 1), 3)
		}
		if n, ok := num(m["holdMs"]); ok {
			st.holdMS = min(max(n, 1), 10000)
		} else if b, _ := m["holdMs"].(bool); b || st.verb == "long_press" {
			st.holdMS = defaultHold
		}
	case "swipe":
		st.ms = defaultSwipeMS
		if n, ok := num(m["ms"]); ok {
			st.ms = min(max(n, 50), 5000)
		}
		if n, ok := num(m["holdMs"]); ok {
			st.ms += min(max(n, 0), 5000)
		}
		switch sv := v.(type) {
		case string:
			st.dir = sv
		case map[string]any:
			if st.from, err = optTarget(sv["from"]); err != nil {
				return st, err
			}
			if st.to, err = optTarget(sv["to"]); err != nil {
				return st, err
			}
			if (st.from == nil) != (st.to == nil) {
				return st, errors.New("swipe needs both from and to")
			}
			st.dir = str(sv["dir"])
		default:
			return st, errors.New(`swipe is "up|down|left|right" or {from, to}`)
		}
		if st.from == nil && !slices.Contains([]string{"up", "down", "left", "right"}, st.dir) {
			return st, fmt.Errorf("swipe direction %q; use up, down, left or right", st.dir)
		}
		if on, err := optTarget(m["on"]); err != nil {
			return st, err
		} else if on != nil {
			st.target = *on
		}
		st.distance = 0.5
		if d, ok := m["distance"].(float64); ok && d > 0 && d <= 1 {
			st.distance = d
		}
	case "type":
		st.text, _ = v.(string)
		if st.text == "" || utf8.RuneCountInString(st.text) > 4096 {
			return st, errors.New("type needs 1 to 4096 characters of text")
		}
		if st.into, err = optTarget(m["into"]); err != nil {
			return st, err
		}
		st.submit, _ = m["submit"].(bool)
	case "key":
		st.text = strings.ToLower(str(v))
		if _, ok := deviceKeys[st.text]; !ok && !keyRe.MatchString(st.text) {
			return st, fmt.Errorf("key %q", str(v))
		}
	case "back", "home", "recents":
	case "web":
		if st.web, err = parseWebStep(m); err != nil {
			return st, err
		}
	case "camera":
		if st.camera, err = parseCamera(v); err != nil {
			return st, err
		}
	case "confirm":
		if st.text, err = parseConfirm(v); err != nil {
			return st, err
		}
	case "launch":
		st.text = str(v)
		if apps.Valid(st.text) != nil {
			return st, fmt.Errorf("launch takes a package name like com.android.settings, not %q", st.text)
		}
	case "open_url":
		st.text = str(v)
		if err := checkURL(st.text); err != nil {
			return st, err
		}
	case "open":
		st.text = str(v)
		if apps.Valid(st.text) == nil {
			st.verb = "launch"
		} else if err := checkURL(st.text); err != nil {
			return st, fmt.Errorf("open takes a package name or a URL: %w", err)
		} else {
			st.verb = "open_url"
		}
	case "wait_for":
		if wm, ok := v.(map[string]any); ok {
			n, ok := num(wm["ms"])
			if !ok || n < 0 {
				return st, errors.New(`wait_for takes a selector or {"ms": n}`)
			}
			st.ms = min(n, int(maxWait/time.Millisecond))
			break
		}
		if st.target, err = parseTarget(v); err != nil {
			return st, err
		}
		st.gone, _ = m["gone"].(bool)
	}
	return st, nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || len(raw) > 4096 {
		return fmt.Errorf("%q is not a URL", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "file", "javascript", "content", "data":
		return fmt.Errorf("%s: URLs are not allowed", u.Scheme)
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func num(v any) (int, bool) {
	f, ok := v.(float64)
	return int(f), ok
}

func optTarget(v any) (*target, error) {
	if v == nil {
		return nil, nil
	}
	t, err := parseTarget(v)
	return &t, err
}

func parseTarget(v any) (target, error) {
	switch tv := v.(type) {
	case string:
		sel, err := ParseSelector(tv)
		if err == nil && len(sel.parts) == 1 && sel.parts[0].kind == matchAt {
			return target{point: &[2]int{sel.parts[0].x, sel.parts[0].y}}, nil
		}
		return target{sels: []Selector{sel}}, err
	case []any:
		if len(tv) == 2 {
			x, okX := tv[0].(float64)
			y, okY := tv[1].(float64)
			if okX && okY {
				return target{point: &[2]int{int(x), int(y)}}, nil
			}
		}
		var t target
		for _, item := range tv {
			s, ok := item.(string)
			if !ok {
				return t, errors.New("a selector list holds strings; coordinates are [x, y]")
			}
			sel, err := ParseSelector(s)
			if err != nil {
				return t, err
			}
			t.sels = append(t.sels, sel)
		}
		if len(t.sels) == 0 {
			return t, errors.New("empty selector list")
		}
		return t, nil
	case map[string]any:
		x, okX := num(tv["x"])
		y, okY := num(tv["y"])
		if okX && okY && x >= 0 && y >= 0 {
			return target{point: &[2]int{x, y}}, nil
		}
	}
	return target{}, errors.New(`a target is a selector string, a list of fallbacks, [x, y] or {"x", "y"}`)
}

type run struct {
	s        *Server
	c        caller
	a        *contract.AgentClient
	dev      devices.Device
	task     string
	tree     *contract.UIHierarchy
	deadline time.Time
	gate     func() error
	blocks   appblock.Blocklist
	approval *approvals.Approval
	digest   string
	web      *webTarget
	evals    []webEval
}

type halt struct {
	status, hint string
	err          *lease.Error
	extra        map[string]any
}

func (h *halt) Error() string { return h.status }

func (h *halt) fill(out map[string]any) {
	out["status"], out["hint"] = h.status, h.hint
	maps.Copy(out, h.extra)
	if h.err == nil {
		return
	}
	if h.err.Holder != nil {
		out["holder"] = map[string]any{"kind": h.err.Holder.Kind, "name": h.err.Holder.Name}
	}
	if h.err.Code == lease.CodeBusy {
		out["position"] = h.err.Position
		out["retryAfterMs"] = h.err.RetryAfter.Milliseconds()
	}
}

func haltOf(err error) *halt {
	var e *lease.Error
	if !errors.As(err, &e) {
		return nil
	}
	return &halt{status: e.Code, hint: e.Hint(), err: e}
}

func (r *run) halted() *halt {
	if r.gate == nil {
		return nil
	}
	return haltOf(r.gate())
}

func (r *run) haltErr() error {
	if h := r.halted(); h != nil {
		return h
	}
	return nil
}

// ui reads the tree, or answers app_blocked while a blocked app is in the
// foreground, so that no step resolves selectors inside it.
func (r *run) ui(ctx context.Context) (contract.UIHierarchy, error) {
	if r.tree == nil {
		h, err := r.a.UIHierarchy(ctx)
		if err != nil {
			return h, err
		}
		r.tree = &h
	}
	if pkg, why := blockedApp(r.blocks, *r.tree); why != "" {
		return contract.UIHierarchy{}, appBlocked(pkg, why)
	}
	return *r.tree, nil
}

func (r *run) sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
	}
	if h := r.halted(); h != nil {
		return h
	}
	return nil
}

// resolve waits for the first selector of t to match, refreshing the tree,
// until timeout.
func (r *run) resolve(ctx context.Context, t target, timeout time.Duration) (Target, error) {
	if t.point != nil {
		return Target{X: t.point[0], Y: t.point[1]}, nil
	}
	until := earliest(r.s.opts.Now().Add(timeout), r.deadline)
	for {
		h, err := r.ui(ctx)
		if err != nil {
			return Target{}, err
		}
		for _, sel := range t.sels {
			if len(sel.Match(h)) > 0 {
				return sel.Resolve(h)
			}
		}
		if r.s.opts.Now().Add(r.s.opts.Poll).After(until) {
			_, err := t.sels[0].Resolve(h)
			return Target{}, err
		}
		r.tree = nil
		if err := r.sleep(ctx, r.s.opts.Poll); err != nil {
			return Target{}, err
		}
	}
}

// guard refuses a step while a blocked app is in the foreground; going home,
// confirming and turning the camera's picture off stay possible, and
// launching a blocked app is refused.
func (r *run) guard(ctx context.Context, st step) error {
	if r.blocks.Empty() {
		return nil
	}
	switch {
	case st.verb == "home", st.verb == "confirm", st.verb == "wait_for" && len(st.target.sels) == 0,
		st.camera != nil && st.camera.source != "":
		return nil
	case st.verb == "launch":
		if why := r.blocks.Match(st.text); why != "" {
			return appBlocked(st.text, why)
		}
	}
	if _, err := r.ui(ctx); err != nil {
		if isHalt(err) {
			return err
		}
		return fmt.Errorf("reading the foreground app: %w", err)
	}
	return nil
}

func (r *run) screenSize(ctx context.Context) (int, int, error) {
	h, err := r.ui(ctx)
	if err != nil {
		return 0, 0, err
	}
	w, ht := 0, 0
	for _, n := range h.Nodes {
		if n.Parent < 0 {
			w, ht = max(w, n.X+n.W), max(ht, n.Y+n.H)
		}
	}
	if w > 0 && ht > 0 {
		return w, ht, nil
	}
	st, err := r.a.Device(ctx)
	if err != nil {
		return 0, 0, err
	}
	if st.ScreenWidth == 0 || st.ScreenHeight == 0 {
		return 0, 0, errors.New("the device reports no screen size; swipe with from and to")
	}
	return st.ScreenWidth, st.ScreenHeight, nil
}

func (r *run) exec(ctx context.Context, st step, ev *activity.Step) error {
	if err := r.guard(ctx, st); err != nil {
		return err
	}
	timeout := cmp.Or(st.timeout, resolveTimeout)
	tapAt := func(t Target) {
		ev.At = []int{t.X, t.Y}
		ev.Bounds = t.Bounds()
	}
	defer func() {
		if st.verb != "wait_for" && st.verb != "confirm" {
			r.tree = nil
		}
	}()
	switch st.verb {
	case "confirm":
		return r.confirm(ctx, ev.Index, st, ev)
	case "web":
		return r.webStep(ctx, st, ev)
	case "camera":
		return r.camera(ctx, st.camera)
	case "tap", "long_press":
		t, err := r.resolve(ctx, st.target, timeout)
		if err != nil {
			return err
		}
		tapAt(t)
		if st.holdMS > 0 {
			return r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputLongPress, X: t.X, Y: t.Y, DurationMS: st.holdMS})
		}
		for i := range st.count {
			if i > 0 {
				if err := r.sleep(ctx, 80*time.Millisecond); err != nil {
					return err
				}
			}
			if err := r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: t.X, Y: t.Y}); err != nil {
				return err
			}
		}
		return nil
	case "swipe":
		var x1, y1, x2, y2 int
		if st.from != nil {
			f, err := r.resolve(ctx, *st.from, timeout)
			if err != nil {
				return err
			}
			to, err := r.resolve(ctx, *st.to, timeout)
			if err != nil {
				return err
			}
			x1, y1, x2, y2 = f.X, f.Y, to.X, to.Y
		} else {
			w, h, err := r.screenSize(ctx)
			if err != nil {
				return err
			}
			cx, cy, bw, bh := w/2, h/2, w, h
			if len(st.target.sels) > 0 {
				t, err := r.resolve(ctx, st.target, timeout)
				if err != nil {
					return err
				}
				cx, cy = t.X, t.Y
				if t.Node != nil {
					bw, bh = t.Node.Node.W, t.Node.Node.H
				}
			}
			dx, dy := int(float64(bw)*st.distance/2), int(float64(bh)*st.distance/2)
			switch st.dir {
			case "up":
				x1, y1, x2, y2 = cx, cy+dy, cx, cy-dy
			case "down":
				x1, y1, x2, y2 = cx, cy-dy, cx, cy+dy
			case "left":
				x1, y1, x2, y2 = cx+dx, cy, cx-dx, cy
			case "right":
				x1, y1, x2, y2 = cx-dx, cy, cx+dx, cy
			}
			x1, y1, x2, y2 = clamp(x1, w), clamp(y1, h), clamp(x2, w), clamp(y2, h)
		}
		ev.At = []int{x1, y1, x2, y2}
		return r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputSwipe, X: x1, Y: y1, X2: x2, Y2: y2, DurationMS: st.ms})
	case "type":
		ev.Chars = utf8.RuneCountInString(st.text)
		if st.into != nil {
			t, err := r.resolve(ctx, *st.into, timeout)
			if err != nil {
				return err
			}
			tapAt(t)
			if err := r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: t.X, Y: t.Y}); err != nil {
				return err
			}
		}
		if err := r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputText, Text: st.text}); err != nil {
			return err
		}
		if st.submit {
			return r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputKey, Key: "ENTER"})
		}
		return nil
	case "key":
		if act, ok := deviceKeys[st.text]; ok {
			return r.a.DeviceAction(ctx, act)
		}
		key := cmp.Or(inputKeys[st.text], strings.ToUpper(strings.ReplaceAll(st.text, "-", "_")))
		return r.a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputKey, Key: key})
	case "back", "home", "recents":
		return r.a.DeviceAction(ctx, deviceKeys[st.verb])
	case "launch":
		res, err := r.a.ADBRun(ctx, contract.ADBRunRequest{Cmd: apps.LaunchCmd(st.text), TimeoutMS: 15000})
		if err != nil {
			return err
		}
		return apps.LaunchResult(st.text, res)
	case "open_url":
		return r.a.OpenURL(ctx, st.text)
	case "wait_for":
		if len(st.target.sels) == 0 {
			return r.sleep(ctx, time.Duration(st.ms)*time.Millisecond)
		}
		if !st.gone {
			t, err := r.resolve(ctx, st.target, cmp.Or(st.timeout, waitTimeout))
			if err == nil {
				ev.Bounds = t.Bounds()
			}
			return err
		}
		until := earliest(r.s.opts.Now().Add(cmp.Or(st.timeout, waitTimeout)), r.deadline)
		for {
			r.tree = nil
			h, err := r.ui(ctx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(st.target.sels, func(s Selector) bool { return len(s.Match(h)) > 0 }) {
				return nil
			}
			if r.s.opts.Now().Add(r.s.opts.Poll).After(until) {
				return fmt.Errorf("%s is still on screen", st.target)
			}
			if err := r.sleep(ctx, r.s.opts.Poll); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("unknown step %q", st.verb)
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func clamp(v, limit int) int { return min(max(v, 0), max(limit-1, 0)) }

func (s *Server) do(ctx context.Context, c caller, in DoInput) *sdk.CallToolResult {
	start := s.opts.Now()
	steps, err := parseSteps(in.Steps)
	if err != nil {
		s.audit(c, "molo_do", "", "", start, err)
		return errorResult(err.Error())
	}
	observe := cmp.Or(in.Observe, "diff")
	if !slices.Contains([]string{"diff", "tree", "none"}, observe) {
		s.audit(c, "molo_do", "", "", start, errors.New("bad observe"))
		return errorResult(fmt.Sprintf("observe is diff, tree or none, not %q", observe))
	}
	for _, st := range steps {
		if st.web == nil {
			continue
		}
		if err := s.canWeb(c, st.web.eval()); err != nil {
			s.audit(c, "molo_do", "", "", start, err)
			return errorResult(err.Error())
		}
	}
	if wait, ok := s.allow(s.limiter(c).calls, len(steps)); !ok {
		s.audit(c, "molo_do", "", "", start, errors.New("rate limited"))
		return s.rateLimited(wait)
	}
	d, err := s.pick(ctx, c, in.Device)
	if err != nil {
		s.audit(c, "molo_do", "", "", start, err)
		return errorResult(err.Error())
	}
	res, err := s.batch(ctx, c, d, in, steps, observe, start)
	s.audit(c, "molo_do", "", d.ID, start, err)
	return res
}

func (s *Server) batch(ctx context.Context, c caller, d devices.Device, in DoInput, steps []step, observe string, start time.Time) (*sdk.CallToolResult, error) {
	r := &run{s: s, c: c, dev: d, task: s.banner(ctx, in.Task), digest: callDigest(c.token.ID, d.ID, in.Steps)}
	from := 1
	if strings.TrimSpace(in.Approval) != "" {
		a, err := s.resume(c, d.ID, in.Approval, r.digest)
		if err != nil {
			return errorResult(err.Error()), err
		}
		r.approval, from = &a, a.Step
	}
	budget := start.Add(s.opts.Budget)
	stepsEnd := budget
	if observe != "none" {
		stepsEnd = budget.Add(-s.opts.Budget / 10)
	}
	parent := ctx
	ctx, cancel := context.WithDeadline(ctx, budget)
	defer cancel()
	actor := c.actor()
	note := clip(in.Note, maxNote)
	call := s.opts.Activity.Publish(activity.Event{
		Device: d.ID, Actor: actor, Type: activity.TypeCall, Tool: "molo_do", Task: r.task, Note: note, Status: activity.StatusRunning,
	})
	out := map[string]any{"ok": false, "completed": from - 1, "device": d.ID, "activityId": call.ID}
	if r.approval != nil {
		out["resumedAt"] = from
	}
	finish := func(status activity.Status, errText string, extra string) (*sdk.CallToolResult, error) {
		s.opts.Activity.Publish(activity.Event{
			Device: d.ID, Actor: actor, Type: activity.TypeCall, Tool: "molo_do", Task: r.task, Status: status,
			Error: errText, MS: s.opts.Now().Sub(start).Milliseconds(),
		})
		var err error
		if errText != "" {
			err = errors.New(errText)
		}
		if out["status"] == CodeAwaiting {
			delete(out, "failedStep")
		}
		res := s.jsonResult(status != activity.StatusOK, out, extra)
		if out["status"] == CodeAwaiting {
			res.IsError = false
		}
		return res, err
	}
	if r.approval != nil {
		if h := decided(*r.approval); h != nil {
			h.fill(out)
			return finish(activity.StatusFailed, h.status, "")
		}
	}
	blocks, err := s.blockList(ctx, d.ID)
	if err != nil {
		out["error"] = "reading the block list: " + err.Error()
		return finish(activity.StatusFailed, "reading the block list failed", "")
	}
	r.blocks = blocks
	if held := lease.From(parent); held != nil {
		r.gate = held.Held
	} else {
		wait := defaultQueue
		if in.WaitMS > 0 {
			wait = min(time.Duration(in.WaitMS)*time.Millisecond, maxQueue)
		}
		req := lease.Request{
			Kind: lease.KindMCP, ID: c.token.ID, Name: c.name, Token: c.token.ID, Priority: lease.PriorityMCP, Wait: min(wait, s.opts.Budget/2), Sticky: lease.Sticky,
		}
		if c.token.LeaseRun != "" {
			req.Kind, req.ID, req.Priority, req.Sticky = lease.KindRun, c.token.LeaseRun, lease.PriorityRun, 0
		}
		l, err := s.opts.Leases.Acquire(ctx, d.ID, req)
		if h := haltOf(err); h != nil {
			h.fill(out)
			return finish(statusOf(h), h.status, "")
		}
		if err != nil {
			out["error"] = err.Error()
			return finish(activity.StatusFailed, err.Error(), "")
		}
		defer l.Release()
		r.gate = l.Check
	}
	a, err := s.agent(ctx, d, earliest(stepsEnd, start.Add(s.opts.WakeTimeout)), r.haltErr)
	var h *halt
	if errors.As(err, &h) {
		h.fill(out)
		return finish(statusOf(h), h.status, "")
	}
	if errors.Is(err, errWaking) {
		out["status"], out["hint"] = "starting", "the device is waking up; call again in a few seconds"
		return finish(activity.StatusFailed, "device starting", "")
	}
	if err != nil {
		out["error"] = err.Error()
		return finish(activity.StatusFailed, err.Error(), "")
	}
	r.a = a
	s.markTraffic(ctx, c, d.ID)
	timeout := defaultTimeout
	if in.TimeoutMS > 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
	}
	r.deadline = earliest(s.opts.Now().Add(timeout), stepsEnd)
	ctx, cancelSteps := context.WithDeadline(ctx, r.deadline.Add(2*time.Second))
	defer cancelSteps()
	releaseScreen, err := s.wakeScreen(ctx, a, d.ID)
	if err != nil {
		out["error"] = err.Error()
		return finish(activity.StatusFailed, "waking the screen failed", "")
	}
	defer releaseScreen()

	var before contract.UIHierarchy
	if observe == "diff" {
		if before, err = r.ui(ctx); err != nil && !isHalt(err) {
			out["error"] = "reading the screen: " + err.Error()
			return finish(activity.StatusFailed, "reading the screen failed", "")
		}
	}
	webRef, hasWeb := firstWebTarget(steps[from-1:])
	var webBefore *contract.CDPResponse
	if hasWeb && observe == "diff" {
		webBefore = r.webSnapshot(ctx, webRef)
	}
	var failure error
	for i, st := range steps {
		if i+1 < from {
			continue
		}
		if h := r.halted(); h != nil {
			failure = h
			out["failedStep"] = i + 1
			break
		}
		ev := &activity.Step{Index: i + 1, Kind: st.verb, Selector: selectorOf(st)}
		if st.web != nil {
			ev.Kind = "web." + st.web.op
		}
		stepStart := s.opts.Now()
		s.opts.Activity.Publish(activity.Event{
			Device: d.ID, Actor: actor, Type: activity.TypeStep, Task: r.task, Note: st.note, Step: ev, Status: activity.StatusRunning,
		})
		err := r.exec(ctx, st, ev)
		done := activity.Event{
			Device: d.ID, Actor: actor, Type: activity.TypeStep, Task: r.task, Note: st.note, Step: ev,
			Status: activity.StatusOK, MS: s.opts.Now().Sub(stepStart).Milliseconds(),
		}
		if err != nil {
			done.Status, done.Error = activity.StatusFailed, err.Error()
		}
		s.opts.Activity.Publish(done)
		if err != nil && st.optional && !isHalt(err) {
			out["completed"] = out["completed"].(int) + 1
			continue
		}
		if err != nil {
			failure = err
			out["failedStep"] = i + 1
			break
		}
		out["completed"] = out["completed"].(int) + 1
	}
	switch {
	case errors.As(failure, &h):
		h.fill(out)
	case failure != nil:
		out["error"] = failure.Error()
		if errors.Is(failure, context.DeadlineExceeded) {
			out["hint"] = "the batch ran out of time; split it or raise timeoutMs (≤50000)"
		}
	default:
		out["ok"] = true
	}
	observed := ""
	octx, ocancel := context.WithDeadline(context.WithoutCancel(parent), earliest(s.opts.Now().Add(10*time.Second), budget))
	defer ocancel()
	if observe != "none" && (h == nil || h.status != CodeAwaiting) {
		r.tree = nil
		after, err := r.ui(octx)
		if blocked, ok := errors.AsType[*halt](err); ok {
			observed = blockedText(fmt.Sprint(blocked.extra["app"]))
		} else if err == nil {
			formatted := mcpfmt.FormatUI(after, "", 0)
			if observe == "diff" {
				observed = mcpfmt.DiffUI(mcpfmt.FormatUI(before, "", 0), formatted)
			} else {
				observed = formatted.Text
			}
			observed = untrusted(observed)
		}
	}
	if hasWeb {
		webObserve := observe
		if h != nil && h.status == CodeAwaiting {
			webObserve = "none"
		}
		if w := r.webObserved(octx, webObserve, webBefore); w != "" {
			observed = strings.TrimSpace(observed + "\n" + w)
		}
		if c.script && len(r.evals) > 0 {
			out["eval"] = r.evals
		}
	}
	switch {
	case h != nil:
		return finish(statusOf(h), h.status, observed)
	case failure != nil:
		return finish(activity.StatusFailed, failure.Error(), observed)
	}
	return finish(activity.StatusOK, "", observed)
}

func statusOf(h *halt) activity.Status {
	switch h.status {
	case lease.CodeStopped:
		return activity.StatusStopped
	case lease.CodeBusy, CodeAppBlocked, CodeDenied, "rate_limited":
		return activity.StatusFailed
	}
	return activity.StatusPaused
}

func isHalt(err error) bool {
	var h *halt
	return errors.As(err, &h)
}

func selectorOf(st step) string {
	switch {
	case st.web != nil:
		return st.web.String()
	case st.into != nil:
		return st.into.String()
	case st.from != nil:
		return st.from.String() + " -> " + st.to.String()
	case st.target.point != nil || len(st.target.sels) > 0:
		return st.target.String()
	case st.camera != nil:
		return st.camera.label
	case st.verb == "launch", st.verb == "open_url", st.verb == "key", st.verb == "confirm":
		return st.text
	case st.dir != "":
		return st.dir
	}
	return ""
}
