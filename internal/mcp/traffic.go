package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/traffic"
)

var trafficLookActions = []string{"traffic", "traffic.get"}

const (
	defaultFlows   = 50
	maxFlows       = 200
	maxTrafficWait = 30 * time.Second
	maxFlowBody    = 16 << 10

	trafficClosedHint = "an app the owner blocked for agents is installed on this device, and flows don't say which app sent them, so its whole traffic is hidden from agents; read the screen instead, or ask the owner"
)

func isTrafficLook(action string) bool { return action == "traffic" || action == "traffic.get" }

func (s *Server) checkTraffic(c caller, in LookInput) error {
	switch {
	case s.opts.Traffic == nil:
		return errors.New("traffic is not available on this server")
	case !c.token.Can(tokens.CapTraffic):
		return errors.New("traffic needs the traffic capability, which this token lacks")
	case strings.TrimSpace(in.Keep) != "":
		return errors.New("traffic answers are not kept as observations: they may hold the apps' tokens; keep what you extracted as a task note")
	}
	return nil
}

func (s *Server) trafficBy(c caller) string { return "agent · " + c.name }

// markTraffic remembers where the caller's molo_do batch on the device
// started, for since: "task".
func (s *Server) markTraffic(ctx context.Context, c caller, device string) {
	if s.opts.Traffic == nil || s.opts.Traffic.Mode(device) == traffic.ModeOff {
		return
	}
	if c.script || !c.token.Can(tokens.CapTraffic) {
		s.opts.Traffic.Check(ctx, device)
		return
	}
	last, err := s.opts.Traffic.AgentLast(ctx, device)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.marks[c.token.ID+"\x00"+device] = last
	s.mu.Unlock()
}

func (s *Server) trafficMark(c caller, device string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.marks[c.token.ID+"\x00"+device]
	return v, ok
}

func (s *Server) lookTraffic(ctx context.Context, c caller, device string, in LookInput) (*sdk.CallToolResult, error) {
	mode := s.opts.Traffic.Mode(device)
	if mode == traffic.ModeOff {
		return nil, traffic.ErrOff
	}
	since, err := traffic.ParseSince(in.Since, s.opts.Now())
	if err != nil {
		return nil, err
	}
	out := map[string]any{"device": device, "mode": mode}
	var hints []string
	if mode == traffic.ModeOnDemand {
		w, err := s.opts.Traffic.AgentOpen(ctx, device, s.trafficBy(c), time.Duration(in.Capture)*time.Minute)
		if closed := trafficClosed(err); closed != nil {
			return s.trafficClosedResult(device, closed), nil
		}
		if err != nil {
			return nil, err
		}
		out["captureUntil"] = w.Until.UTC().Format(time.RFC3339)
		hints = append(hints, "on-demand: HTTPS is decrypted only while a capture window is open (this call opened or extended yours, up to 30 min); HTTPS from before it shows as tunnels")
	}
	q := contract.MITMQuery{Limit: max(1, min(cmp.Or(in.Limit, defaultFlows), maxFlows))}
	if in.Filter != nil {
		f := in.Filter.Query()
		f.Limit = q.Limit
		q = f
	}
	mark, marked := s.trafficMark(c, device)
	if since.Task && !marked {
		hints = append(hints, `since "task" starts at your last molo_do batch on this device and there was none yet: showing the newest flows`)
	}
	since.Apply(&q, mark)
	if in.WaitMS > 0 {
		q.Wait = int(min(time.Duration(in.WaitMS)*time.Millisecond, maxTrafficWait).Milliseconds())
	}
	f, err := s.opts.Traffic.AgentFlows(ctx, device, q)
	if closed := trafficClosed(err); closed != nil {
		return s.trafficClosedResult(device, closed), nil
	}
	if err != nil {
		return nil, err
	}
	rows := traffic.Summaries(f.Flows)
	out["flows"], out["last"] = rows, f.Last
	if f.More {
		out["more"] = true
	}
	tunnels, tlsErrors := 0, 0
	for _, r := range rows {
		if r.Tunnel {
			tunnels++
		}
		if e := strings.ToLower(r.Error); strings.Contains(e, "tls") || strings.Contains(e, "certificate") || strings.Contains(e, "handshake") {
			tlsErrors++
		}
	}
	if tlsErrors > 0 {
		hints = append(hints, "TLS errors: the app may pin its certificates, so its HTTPS can't be decrypted; read its screen instead")
	}
	if tunnels > 0 && mode == traffic.ModeAlways {
		hints = append(hints, "tunnel: HTTPS that was not decrypted, e.g. a connection opened before decryption came on")
	}
	hints = append(hints, "pass since=last to get only newer flows; molo_look traffic.get {id} for headers and bodies")
	out["hint"] = strings.Join(hints, ". ")
	return s.textResult(untrustedFrom("traffic", mustJSON(out))), nil
}

func (s *Server) lookFlow(ctx context.Context, device string, in LookInput) (*sdk.CallToolResult, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, errors.New("traffic.get needs id: a flow id from molo_look traffic")
	}
	f, err := s.opts.Traffic.AgentFlow(ctx, device, id)
	if closed := trafficClosed(err); closed != nil {
		return s.trafficClosedResult(device, closed), nil
	}
	if err != nil {
		return nil, err
	}
	d := traffic.Details(traffic.Masked(f, s.opts.Mask), maxFlowBody)
	out := map[string]any{"device": device, "flow": d}
	if d.Cut {
		out["hint"] = fmt.Sprintf("the body was cut at %d KB here (or by the agent); scripts read whole bodies with traffic.json(flow)", maxFlowBody>>10)
	}
	return s.textResult(untrustedFrom("traffic", mustJSON(out))), nil
}

func trafficClosed(err error) *appblock.TrafficClosed {
	closed, _ := errors.AsType[*appblock.TrafficClosed](err)
	return closed
}

func (s *Server) trafficClosedResult(device string, c *appblock.TrafficClosed) *sdk.CallToolResult {
	return s.jsonResult(false, map[string]any{
		"ok": false, "device": device, "status": CodeAppBlocked, "app": c.App, "reason": c.Reason, "hint": trafficClosedHint,
	})
}

var untrustedTag = regexp.MustCompile(`(?i)<(\s*/?\s*untrusted)`)

func untrustedFrom(source, text string) string {
	text = untrustedTag.ReplaceAllString(text, "<\\$1")
	return "<untrusted source=\"" + source + "\">\n" + text + "\n</untrusted>"
}
