package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/mcpfmt"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/traffic"
)

const (
	defaultWebNodes = 150
	maxWebNodes     = 400
	defaultWebText  = 12000
	maxWebText      = 20000
	defaultWebLogs  = 40
	maxWebLogs      = 200
	maxWebValue     = 16384
	maxWebJS        = 16384
	maxWebResult    = 4000
	webStepTimeout  = 15 * time.Second

	noWebTargetHint = "no debuggable WebView or Chrome page is open: open the page first. WebView debugging is on in Chrome and in apps built debuggable; release apps keep it off (Molo can't switch it on yet)"
)

var (
	webLookOps = []string{"targets", "dom", "text", "find", "console", "network"}
	webOps     = []string{"click", "tap", "fill", "type", "select", "scroll", "key", "navigate", "wait", "eval"}
	webKeys    = []string{"sel", "value", "url", "js", "key", "dir", "amount", "label", "index", "checked", "submit", "gone", "text", "target"}
	webNodeRe  = regexp.MustCompile(`^w(\d{1,18})$`)
	webRoleRe  = regexp.MustCompile(`^role=([a-zA-Z]+)(?:\[name=(.+)\])?$`)
	webKeyRe   = regexp.MustCompile(`^[A-Za-z0-9]{1,24}$`)
)

// webTarget is a DevTools target with the app it belongs to.
type webTarget struct {
	contract.DevToolsTarget
	App string
}

type hiddenTarget struct {
	ID, App, Reason string
}

type webSel struct {
	raw              string
	node             int64
	css, text, role  string
	selectorOrNodeID bool
}

func parseWebSel(raw string) (webSel, error) {
	s := strings.TrimSpace(raw)
	if s == "" || utf8.RuneCountInString(s) > 1024 {
		return webSel{}, errors.New("a web selector is 1 to 1024 characters: w12, css=…, text=… or role=button[name=…]")
	}
	out := webSel{raw: s}
	if m := webNodeRe.FindStringSubmatch(s); m != nil {
		out.node, _ = strconv.ParseInt(m[1], 10, 64)
		out.selectorOrNodeID = true
		return out, nil
	}
	if css, ok := strings.CutPrefix(s, "css="); ok && strings.TrimSpace(css) != "" {
		out.css = strings.TrimSpace(css)
		out.selectorOrNodeID = true
		return out, nil
	}
	if m := webRoleRe.FindStringSubmatch(s); m != nil {
		out.role, out.text = strings.ToLower(m[1]), strings.TrimSpace(m[2])
		return out, nil
	}
	out.text = strings.TrimSpace(strings.TrimPrefix(s, "text="))
	if out.text == "" {
		return webSel{}, fmt.Errorf("web selector %q has no text", raw)
	}
	return out, nil
}

func (w webSel) apply(req *contract.CDPRequest) {
	req.NodeID, req.Selector, req.Text, req.Role = w.node, w.css, w.text, w.role
}

// webApp is the package a target's process belongs to.
func webApp(t contract.DevToolsTarget) string {
	pkg, _, _ := strings.Cut(strings.TrimSpace(t.Process), ":")
	if apps.Valid(pkg) != nil {
		return ""
	}
	return pkg
}

// webTargets lists the DevTools targets of apps agents may see; targets of
// blocked apps, and of apps that can't be told while a block list is on,
// are hidden.
func (s *Server) webTargets(ctx context.Context, a *contract.AgentClient, blocks appblock.Blocklist) ([]webTarget, []hiddenTarget, error) {
	list, err := a.Targets(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("listing WebView targets: %w", err)
	}
	byPID := map[int]string{}
	var allowed []webTarget
	var hidden []hiddenTarget
	for _, t := range list {
		app := webApp(t)
		if app == "" && t.PID > 0 {
			got, ok := byPID[t.PID]
			if !ok {
				got = processApp(ctx, a, t.PID)
				byPID[t.PID] = got
			}
			app = got
		}
		switch {
		case app == "" && !blocks.Empty():
			hidden = append(hidden, hiddenTarget{ID: t.ID, Reason: "unknown app"})
		case blocks.Match(app) != "":
			hidden = append(hidden, hiddenTarget{ID: t.ID, App: app, Reason: blocks.Match(app)})
		default:
			allowed = append(allowed, webTarget{DevToolsTarget: t, App: app})
		}
	}
	return allowed, hidden, nil
}

func processApp(ctx context.Context, a *contract.AgentClient, pid int) string {
	res, err := a.ADBRun(ctx, contract.ADBRunRequest{Cmd: fmt.Sprintf("cat /proc/%d/cmdline", pid), TimeoutMS: 5000})
	if err != nil || res.ExitCode != 0 {
		return ""
	}
	name, _, _ := strings.Cut(res.Output, "\x00")
	return webApp(contract.DevToolsTarget{Process: strings.TrimSpace(name)})
}

var errNoWebTarget = errors.New(noWebTargetHint)

// pickWebTarget finds the target by id, or the first page when ref is empty.
func pickWebTarget(allowed []webTarget, hidden []hiddenTarget, ref string) (webTarget, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		for _, t := range allowed {
			if t.Type == "page" {
				return t, nil
			}
		}
		return webTarget{}, errNoWebTarget
	}
	for _, t := range allowed {
		if t.ID == ref {
			return t, nil
		}
	}
	for _, h := range hidden {
		if h.ID == ref {
			return webTarget{}, appBlocked(cmp.Or(h.App, "unknown"), h.Reason)
		}
	}
	var ids []string
	for _, t := range allowed {
		ids = append(ids, t.ID)
	}
	if len(ids) == 0 {
		return webTarget{}, fmt.Errorf("no web target %q: %w", ref, errNoWebTarget)
	}
	return webTarget{}, fmt.Errorf("no web target %q; targets: %s (molo_look web op=targets)", ref, strings.Join(ids, ", "))
}

// WebQuery is what molo_look web and a script's web.* read ask for.
type WebQuery struct {
	Op       string
	Target   string
	Sel      string
	Find     string
	MaxNodes int
	Limit    int
	Errors   bool
	Request  string
	Details  bool
}

type webTargetRow struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	App   string `json:"app,omitempty"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
}

type webConsoleRow struct {
	Target string `json:"target"`
	Level  string `json:"level"`
	Source string `json:"source,omitempty"`
	Text   string `json:"text"`
	URL    string `json:"url,omitempty"`
	Line   int    `json:"line,omitempty"`
}

type webRequestRow struct {
	Target string `json:"target"`
	traffic.Flow
}

// webRead answers molo_look web and the script reads: text for agents and
// the same answer as data for scripts.
func (s *Server) webRead(ctx context.Context, a *contract.AgentClient, blocks appblock.Blocklist, q WebQuery) (string, any, error) {
	allowed, hidden, err := s.webTargets(ctx, a, blocks)
	if err != nil {
		return "", nil, err
	}
	switch q.Op {
	case "targets":
		rows := []webTargetRow{}
		for _, t := range allowed {
			rows = append(rows, webTargetRow{ID: t.ID, Type: t.Type, App: t.App, Title: clip(t.Title, 80), URL: t.URL})
		}
		out := map[string]any{"targets": rows}
		if len(hidden) > 0 {
			out["hidden"] = len(hidden)
		}
		switch {
		case len(rows) == 0:
			out["hint"] = noWebTargetHint
		default:
			out["hint"] = "pass target to pick one; without it web reads and steps use the first page"
		}
		if len(hidden) > 0 {
			out["hint"] = fmt.Sprint(out["hint"]) + ". hidden: targets of apps the owner blocked for agents (or whose app can't be told)"
		}
		return mustJSON(out), rows, nil
	case "console", "network":
		return s.webLogs(ctx, a, allowed, hidden, q)
	}
	t, err := pickWebTarget(allowed, hidden, q.Target)
	if err != nil {
		return "", nil, err
	}
	req := contract.CDPRequest{Socket: t.Socket, TargetID: t.ID}
	if q.Sel != "" {
		sel, err := parseWebSel(q.Sel)
		if err != nil {
			return "", nil, err
		}
		if q.Op != "find" && !sel.selectorOrNodeID {
			return "", nil, fmt.Errorf("%s takes sel as a w12 ref or css=…", q.Op)
		}
		sel.apply(&req)
	}
	switch q.Op {
	case "dom":
		n := min(max(cmp.Or(q.MaxNodes, defaultWebNodes), 1), maxWebNodes)
		req.Op, req.Selectors, req.MaxNodes = "snapshot", true, n
		resp, err := a.DevToolsCDP(ctx, req)
		if err != nil {
			return "", nil, err
		}
		text := mcpfmt.FormatAXTree(resp, q.Find, n)
		return text, text, nil
	case "text":
		req.Op, req.MaxNodes = "text", min(max(cmp.Or(q.MaxNodes, defaultWebText), 256), maxWebText)
		resp, err := a.DevToolsCDP(ctx, req)
		if err != nil {
			return "", nil, err
		}
		text := strings.TrimSpace(resp.Result)
		if text == "" {
			text = "(no visible text)"
		}
		return fmt.Sprintf("target=%s url=%s\n%s", t.ID, cmp.Or(resp.URL, t.URL), text), text, nil
	case "find":
		query := strings.TrimSpace(q.Find)
		if query == "" && req.Text == "" && req.Role == "" {
			return "", nil, errors.New("find needs find (text, id, test id, placeholder …) or sel role=…")
		}
		req.Op, req.Query, req.MaxNodes = "find", cmp.Or(query, req.Text), min(max(cmp.Or(q.Limit, 30), 1), 150)
		req.Text = ""
		resp, err := a.DevToolsCDP(ctx, req)
		if err != nil {
			return "", nil, err
		}
		text := mcpfmt.FormatWebFind(resp, cmp.Or(req.Query, req.Role))
		return text, text, nil
	}
	return "", nil, fmt.Errorf("web op is %s, not %q", strings.Join(webLookOps, ", "), q.Op)
}

func (s *Server) webLogs(ctx context.Context, a *contract.AgentClient, allowed []webTarget, hidden []hiddenTarget, q WebQuery) (string, any, error) {
	ids := map[string]bool{}
	target := ""
	if strings.TrimSpace(q.Target) != "" {
		t, err := pickWebTarget(allowed, hidden, q.Target)
		if err != nil {
			return "", nil, err
		}
		target = t.ID
		ids[t.ID] = true
	} else {
		for _, t := range allowed {
			ids[t.ID] = true
		}
	}
	limit := min(max(cmp.Or(q.Limit, defaultWebLogs), 1), maxWebLogs)
	if q.Op == "network" && strings.TrimSpace(q.Request) != "" {
		if !q.Details {
			return "", nil, errors.New("request details (headers and bodies) need the traffic capability, which this token lacks; the list needs only web")
		}
		sum, err := a.DevToolsSummary(ctx, contract.DevToolsSummaryQuery{Kind: "network", Target: target, RequestID: strings.TrimSpace(q.Request), IncludeBody: true, Limit: 1})
		if err != nil {
			return "", nil, err
		}
		for _, e := range sum.Requests {
			if e.Request != nil && ids[e.Target] {
				d := traffic.Details(traffic.Masked(*e.Request, s.opts.Mask), maxFlowBody)
				out := map[string]any{"target": e.Target, "request": d}
				return mustJSON(out), out, nil
			}
		}
		return "", nil, fmt.Errorf("no request %q from a page agents may see", q.Request)
	}
	kind := q.Op
	fetch := limit
	if target == "" {
		fetch = maxWebLogs
	}
	query := contract.DevToolsSummaryQuery{Kind: kind, Target: target, Limit: fetch, OnlyErrors: q.Errors && kind == "console", FailedOnly: q.Errors && kind == "network"}
	if f := strings.TrimSpace(q.Find); f != "" {
		if kind == "network" {
			query.URLPattern = clip(f, 200)
		} else {
			query.Pattern = clip(f, 200)
		}
	}
	sum, err := a.DevToolsSummary(ctx, query)
	if err != nil {
		return "", nil, err
	}
	out := map[string]any{}
	hint := "entries of pages agents may see, oldest first; pages that closed and apps the owner blocked are left out"
	if kind == "console" {
		rows := []webConsoleRow{}
		for _, e := range sum.Console {
			if e.Console == nil || !ids[e.Target] {
				continue
			}
			c := e.Console
			rows = append(rows, webConsoleRow{Target: e.Target, Level: c.Level, Source: c.Source, Text: clip(c.Text, 300), URL: c.URL, Line: c.Line})
		}
		out["console"] = tail(rows, limit)
		out["hint"] = hint
		return mustJSON(out), out["console"], nil
	}
	rows := []webRequestRow{}
	for _, e := range sum.Requests {
		if e.Request == nil || !ids[e.Target] {
			continue
		}
		rows = append(rows, webRequestRow{Target: e.Target, Flow: traffic.Summary(*e.Request)})
	}
	out["requests"] = tail(rows, limit)
	if q.Details {
		hint += "; request {request: id} for headers and bodies"
	}
	out["hint"] = hint
	return mustJSON(out), out["requests"], nil
}

func tail[T any](list []T, n int) []T {
	if len(list) > n {
		return list[len(list)-n:]
	}
	return list
}

func (s *Server) canWeb(c caller, eval bool) error {
	switch {
	case c.script:
		return nil
	case !c.token.Can(tokens.CapWeb):
		return errors.New("web needs the web capability, which this token lacks")
	case eval && !c.token.Can(tokens.CapWebEval):
		return errors.New("JavaScript in the page (web eval, wait js) needs the web.eval capability, which this token lacks")
	}
	return nil
}

func (s *Server) checkWeb(c caller, in LookInput) error {
	if err := s.canWeb(c, false); err != nil {
		return err
	}
	if strings.TrimSpace(in.Keep) != "" && (in.Op == "console" || in.Op == "network") {
		return errors.New("web console and network answers are not kept as observations: they may hold the page's tokens; keep what you extracted as a task note")
	}
	return nil
}

func (s *Server) lookWeb(ctx context.Context, c caller, a *contract.AgentClient, device string, blocks appblock.Blocklist, in LookInput) (*sdk.CallToolResult, error) {
	op := cmp.Or(strings.TrimSpace(in.Op), "dom")
	if !slices.Contains(webLookOps, op) {
		return nil, fmt.Errorf("web op is %s, not %q (molo_help web)", strings.Join(webLookOps, ", "), op)
	}
	text, _, err := s.webRead(ctx, a, blocks, WebQuery{
		Op: op, Target: in.Target, Sel: in.Sel, Find: in.Find, MaxNodes: in.MaxNodes, Limit: in.Limit, Errors: in.Errors,
		Request: in.Request, Details: c.script || c.token.Can(tokens.CapTraffic),
	})
	if h, ok := errors.AsType[*halt](err); ok && h.status == CodeAppBlocked {
		return s.blockedResult(device, fmt.Sprint(h.extra["app"]), fmt.Sprint(h.extra["reason"])), nil
	}
	if err != nil {
		return nil, err
	}
	return s.textResult(untrustedFrom("web", text)), nil
}

// ScriptWeb is a script's web.* read on the run's device; params is
// {op, target?, sel?, find?, maxNodes?, limit?, errors?, request?, details?}
// and details (headers and bodies) is the runner's to set.
func (s *Server) ScriptWeb(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error) {
	var in struct {
		Op       string `json:"op"`
		Target   string `json:"target"`
		Sel      string `json:"sel"`
		Find     string `json:"find"`
		MaxNodes int    `json:"maxNodes"`
		Limit    int    `json:"limit"`
		Errors   bool   `json:"errors"`
		Request  string `json:"request"`
		Details  bool   `json:"details"`
	}
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	if !slices.Contains(webLookOps, in.Op) {
		return nil, fmt.Errorf("web op is %s, not %q", strings.Join(webLookOps, ", "), in.Op)
	}
	c := scriptCaller(actor)
	start := s.opts.Now()
	d, err := s.pick(ctx, c, device)
	if err != nil {
		return nil, err
	}
	data, err := s.scriptWeb(ctx, d, WebQuery(in))
	s.audit(c, "molo_look", "web", d.ID, start, err)
	return data, err
}

func (s *Server) scriptWeb(ctx context.Context, d devices.Device, q WebQuery) (any, error) {
	deadline := s.opts.Now().Add(min(s.opts.WakeTimeout, s.opts.Budget))
	a, err := s.agent(ctx, d, deadline, nil)
	if err != nil {
		return nil, err
	}
	blocks, err := s.blockList(ctx, d.ID)
	if err != nil {
		return nil, fmt.Errorf("reading the block list: %w", err)
	}
	release, err := s.wakeScreen(ctx, a, d.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	_, data, err := s.webRead(ctx, a, blocks, q)
	if h, ok := errors.AsType[*halt](err); ok {
		return nil, fmt.Errorf("%s: %v (%s)", h.status, h.extra["app"], h.hint)
	}
	return data, err
}

type webStep struct {
	op      string
	sel     *webSel
	value   string
	url     string
	js      string
	key     string
	dir     string
	amount  float64
	label   string
	index   *int
	checked *bool
	submit  bool
	gone    string
	text    string
	target  string
}

func (w *webStep) eval() bool { return w.op == "eval" || w.js != "" }

func parseWebStep(m map[string]any) (*webStep, error) {
	w := &webStep{op: strings.ToLower(str(m["web"]))}
	if !slices.Contains(webOps, w.op) {
		return nil, fmt.Errorf("web is %s, not %q", strings.Join(webOps, ", "), str(m["web"]))
	}
	for k, v := range m {
		if !slices.Contains(webKeys, k) {
			continue
		}
		if _, ok := v.(string); !ok && k != "amount" && k != "index" && k != "checked" && k != "submit" {
			return nil, fmt.Errorf("web %s takes %s as a string", w.op, k)
		}
	}
	if raw, ok := m["sel"].(string); ok {
		sel, err := parseWebSel(raw)
		if err != nil {
			return nil, err
		}
		w.sel = &sel
	}
	w.value, _ = m["value"].(string)
	w.url, w.js, w.key = str(m["url"]), str(m["js"]), str(m["key"])
	w.dir, w.label, w.gone, w.text, w.target = strings.ToLower(str(m["dir"])), str(m["label"]), str(m["gone"]), str(m["text"]), str(m["target"])
	w.submit, _ = m["submit"].(bool)
	if f, ok := m["amount"].(float64); ok {
		w.amount = f
	}
	if f, ok := m["index"].(float64); ok {
		i := int(f)
		w.index = &i
	}
	if b, ok := m["checked"].(bool); ok {
		w.checked = &b
	}
	needSel := func() error {
		if w.sel == nil {
			return fmt.Errorf("web %s needs sel: w12, css=…, text=… or role=button[name=…]", w.op)
		}
		return nil
	}
	switch w.op {
	case "click", "tap":
		return w, needSel()
	case "fill":
		if utf8.RuneCountInString(w.value) > maxWebValue {
			return nil, fmt.Errorf("web fill takes up to %d characters of value", maxWebValue)
		}
		return w, needSel()
	case "type":
		if w.value == "" || utf8.RuneCountInString(w.value) > 4096 {
			return nil, errors.New("web type needs value: 1 to 4096 characters")
		}
	case "select":
		if w.value == "" && w.label == "" && w.index == nil && w.checked == nil {
			return nil, errors.New("web select needs value, label, index or checked")
		}
		return w, needSel()
	case "scroll":
		w.dir = cmp.Or(w.dir, "down")
		if !slices.Contains([]string{"up", "down", "left", "right"}, w.dir) {
			return nil, fmt.Errorf("web scroll dir is up, down, left or right, not %q", w.dir)
		}
		if w.amount < 0 || w.amount > 10000 {
			return nil, errors.New("web scroll amount is 1 to 10000 CSS pixels")
		}
	case "key":
		if !webKeyRe.MatchString(w.key) {
			return nil, fmt.Errorf("web key takes a key name like Enter, Tab, ArrowDown or a, not %q", w.key)
		}
	case "navigate":
		if err := checkURL(w.url); err != nil {
			return nil, err
		}
		if u := strings.ToLower(w.url); !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return nil, errors.New("web navigate takes an http or https URL")
		}
	case "wait":
		if w.sel != nil && w.sel.css == "" && (w.sel.text == "" || w.sel.role != "") {
			return nil, errors.New("web wait takes sel as css=… or text=…")
		}
		if w.sel == nil && w.text == "" && w.gone == "" && w.js == "" {
			return nil, errors.New("web wait needs sel, text, gone or js")
		}
		if len(w.js) > maxWebJS {
			return nil, fmt.Errorf("web wait js is up to %d bytes", maxWebJS)
		}
	case "eval":
		if w.js == "" || len(w.js) > maxWebJS {
			return nil, fmt.Errorf("web eval needs js: 1 to %d bytes of JavaScript", maxWebJS)
		}
	}
	return w, nil
}

func (w *webStep) String() string {
	switch {
	case w.sel != nil:
		return w.op + " " + w.sel.raw
	case w.op == "navigate":
		return w.op + " " + w.url
	case w.op == "key":
		return w.op + " " + w.key
	case w.op == "scroll":
		return w.op + " " + w.dir
	case w.op == "wait":
		return w.op + " " + cmp.Or(w.text, w.gone, "js")
	}
	return w.op
}

func (w *webStep) request(t webTarget, timeout time.Duration) contract.CDPRequest {
	req := contract.CDPRequest{Socket: t.Socket, TargetID: t.ID, Op: w.op, TimeoutMS: int(max(timeout, 100*time.Millisecond).Milliseconds())}
	if w.sel != nil {
		w.sel.apply(&req)
	}
	switch w.op {
	case "fill", "type":
		req.Value, req.Submit = w.value, w.submit
	case "select":
		req.Value, req.Label, req.Index, req.Checked = w.value, w.label, w.index, w.checked
	case "scroll":
		req.Direction = w.dir
		if w.amount > 0 {
			switch w.dir {
			case "up":
				req.DeltaY = -w.amount
			case "down":
				req.DeltaY = w.amount
			case "left":
				req.DeltaX = -w.amount
			case "right":
				req.DeltaX = w.amount
			}
		}
	case "key":
		req.Key = w.key
	case "navigate":
		req.URL = w.url
	case "wait":
		req.NodeID, req.Text, req.Role = 0, "", ""
		if w.sel != nil && w.sel.text != "" {
			req.Value = w.sel.text
		}
		req.Value = cmp.Or(w.text, req.Value)
		req.Gone, req.JS = w.gone, w.js
	case "eval":
		req.Expr = w.js
	}
	return req
}

type webEval struct {
	Step   int    `json:"step"`
	Result string `json:"result"`
}

// webTarget waits for the step's target, or the batch's last one (or another
// page of its app once it closed), to be open and allowed.
func (r *run) webTarget(ctx context.Context, ref string, timeout time.Duration) (webTarget, error) {
	sticky := ref == "" && r.web != nil
	if sticky {
		ref = r.web.ID
	}
	until := earliest(r.s.opts.Now().Add(timeout), r.deadline)
	for {
		allowed, hidden, err := r.s.webTargets(ctx, r.a, r.blocks)
		if err != nil {
			return webTarget{}, err
		}
		t, err := pickWebTarget(allowed, hidden, ref)
		if err != nil && sticky && !isHalt(err) && r.web.App != "" {
			t, err = pickWebTarget(sameApp(allowed, r.web.App), hidden, "")
		}
		if err == nil {
			r.web = &t
			return t, nil
		}
		if isHalt(err) || r.s.opts.Now().Add(r.s.opts.Poll).After(until) {
			return webTarget{}, err
		}
		if err := r.sleep(ctx, r.s.opts.Poll); err != nil {
			return webTarget{}, err
		}
	}
}

func sameApp(list []webTarget, app string) []webTarget {
	var out []webTarget
	for _, t := range list {
		if t.App == app {
			out = append(out, t)
		}
	}
	return out
}

func (r *run) webStep(ctx context.Context, st step, ev *activity.Step) error {
	w := st.web
	if w.op == "fill" || w.op == "type" {
		ev.Chars = utf8.RuneCountInString(w.value)
	}
	t, err := r.webTarget(ctx, w.target, cmp.Or(st.timeout, resolveTimeout))
	if err != nil {
		return err
	}
	timeout := cmp.Or(st.timeout, webStepTimeout)
	if w.op == "wait" {
		timeout = cmp.Or(st.timeout, waitTimeout)
	}
	timeout = min(timeout, max(r.deadline.Sub(r.s.opts.Now()), 0))
	resp, err := r.a.DevToolsCDP(ctx, w.request(t, timeout))
	if err != nil {
		return err
	}
	if resp.Exception != "" {
		return fmt.Errorf("the page threw: %s", clip(resp.Exception, 200))
	}
	if w.op == "eval" {
		r.evals = append(r.evals, webEval{Step: ev.Index, Result: clip(resp.Result, maxWebResult)})
	}
	return nil
}

// webSnapshot reads the DOM of the batch's web target for observe; it never
// fails the batch.
func (r *run) webSnapshot(ctx context.Context, ref string) *contract.CDPResponse {
	allowed, hidden, err := r.s.webTargets(ctx, r.a, r.blocks)
	if err != nil {
		return nil
	}
	t, err := pickWebTarget(allowed, hidden, ref)
	if err != nil {
		return nil
	}
	resp, err := r.a.DevToolsCDP(ctx, contract.CDPRequest{Socket: t.Socket, TargetID: t.ID, Op: "snapshot", MaxNodes: defaultWebNodes})
	if err != nil {
		return nil
	}
	return &resp
}

func (r *run) webObserved(ctx context.Context, observe string, before *contract.CDPResponse) string {
	var parts []string
	if observe != "none" && r.web != nil {
		if after := r.webSnapshot(ctx, r.web.ID); after != nil {
			if observe == "diff" && before != nil && before.Target.ID == after.Target.ID {
				parts = append(parts, mcpfmt.DiffAXTree(*before, *after))
			} else {
				parts = append(parts, mcpfmt.FormatAXTree(*after, "", 120))
			}
		}
	}
	for _, e := range r.evals {
		parts = append(parts, fmt.Sprintf("step %d eval => %s", e.Step, e.Result))
	}
	if len(parts) == 0 {
		return ""
	}
	return untrustedFrom("web", strings.Join(parts, "\n"))
}

func firstWebTarget(steps []step) (string, bool) {
	for _, st := range steps {
		if st.web != nil {
			return st.web.target, true
		}
	}
	return "", false
}
