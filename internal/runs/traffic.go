package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/traffic"
)

// Traffic is what traffic.* in scripts reads: internal/traffic.
type Traffic interface {
	Mode(id string) traffic.Mode
	AgentOpen(ctx context.Context, id, by string, d time.Duration) (traffic.Window, error)
	Close(ctx context.Context, id, window string)
	AgentFlows(ctx context.Context, id string, q contract.MITMQuery) (contract.MITMFlows, error)
	AgentFlow(ctx context.Context, id, flow string) (contract.DevToolsRequest, error)
	AgentLast(ctx context.Context, id string) (int64, error)
}

const (
	defaultTrafficWait = 10 * time.Second
	maxTrafficFlows    = 500
)

// trafficRun is a run's view of the device's traffic: the seq it started
// at and the seq the latest device.do started at.
type trafficRun struct {
	mu    sync.Mutex
	start int64
	mark  int64
}

// openTraffic opens the run's capture window in on-demand mode and notes
// where the run's flows start; close ends the window.
func (r *Runner) openTraffic(ctx context.Context, device, by string, caps []string, timeout time.Duration) (*trafficRun, func()) {
	tr := &trafficRun{}
	if r.opts.Traffic == nil || !slices.Contains(caps, "traffic") || r.opts.Traffic.Mode(device) == traffic.ModeOff {
		return tr, func() {}
	}
	closeFn := func() {}
	if r.opts.Traffic.Mode(device) == traffic.ModeOnDemand {
		w, err := r.opts.Traffic.AgentOpen(ctx, device, by, min(timeout, traffic.MaxWindow))
		if err == nil {
			closeFn = func() { r.opts.Traffic.Close(context.WithoutCancel(ctx), device, w.ID) }
		}
	}
	if last, err := r.opts.Traffic.AgentLast(ctx, device); err == nil {
		tr.start, tr.mark = last, last
	}
	return tr, closeFn
}

func (b *backend) markTraffic(ctx context.Context, device string) {
	if b.tr == nil || b.r.opts.Traffic == nil || !slices.Contains(b.caps, "traffic") || b.r.opts.Traffic.Mode(device) == traffic.ModeOff {
		return
	}
	if last, err := b.r.opts.Traffic.AgentLast(ctx, device); err == nil {
		b.tr.mu.Lock()
		b.tr.mark = last
		b.tr.mu.Unlock()
	}
}

type trafficParams struct {
	traffic.Filter
	Since     any    `json:"since"`
	TimeoutMS int    `json:"timeoutMs"`
	ID        string `json:"id"`
}

func (b *backend) traffic(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	if !slices.Contains(b.caps, "traffic") {
		return nil, fmt.Errorf(`%s needs "traffic" in meta.needs`, method)
	}
	if b.r.opts.Traffic == nil {
		return nil, fmt.Errorf("%s: traffic is not available on this server", method)
	}
	var p trafficParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	device := b.l.run.Device
	switch method {
	case "traffic.mark":
		last, err := b.r.opts.Traffic.AgentLast(ctx, device)
		switch {
		case errors.Is(err, devices.ErrNotRunning):
			return 0, nil
		case err != nil:
			return nil, b.trafficErr(method, err)
		}
		return last, nil
	case "traffic.flows":
		q := p.Query()
		q.Limit = maxTrafficFlows
		if err := b.since(p.Since, &q); err != nil {
			return nil, b.trafficErr(method, err)
		}
		f, err := b.r.opts.Traffic.AgentFlows(ctx, device, q)
		if err != nil {
			return nil, b.trafficErr(method, err)
		}
		return b.masked(traffic.Summaries(f.Flows), nil)
	case "traffic.wait":
		q := p.Query()
		q.Limit = 1
		if err := b.since(p.Since, &q); err != nil {
			return nil, b.trafficErr(method, err)
		}
		if q.Since == 0 && q.SinceTime == 0 {
			b.tr.mu.Lock()
			q.Since = b.tr.mark
			b.tr.mu.Unlock()
		}
		wait := cmp.Or(time.Duration(p.TimeoutMS)*time.Millisecond, defaultTrafficWait)
		q.Wait = int(min(wait, contract.MaxMITMWait*time.Millisecond).Milliseconds())
		f, err := b.r.opts.Traffic.AgentFlows(ctx, device, q)
		if err != nil {
			return nil, b.trafficErr("traffic.waitFor", err)
		}
		if len(f.Flows) == 0 {
			return nil, fmt.Errorf("traffic.waitFor: no matching flow within %d ms", q.Wait)
		}
		return b.masked(traffic.Summary(f.Flows[0]), nil)
	case "traffic.get":
		if p.ID == "" {
			return nil, errors.New("traffic.json needs a flow from traffic.capture or traffic.waitFor")
		}
		f, err := b.r.opts.Traffic.AgentFlow(ctx, device, p.ID)
		if err != nil {
			return nil, b.trafficErr("traffic.json", err)
		}
		if f.BodyBase64 || f.Body == "" {
			return nil, fmt.Errorf("traffic.json: flow %s has no text body (%s)", p.ID, cmp.Or(f.BodySkipped, "empty"))
		}
		v, err := traffic.JSON(f)
		if err != nil {
			return nil, fmt.Errorf("traffic.json: the body of %s is not JSON%s", p.ID, cutNote(f))
		}
		return b.masked(v, nil)
	}
	return nil, fmt.Errorf("unknown call %q", method)
}

func cutNote(f contract.DevToolsRequest) string {
	if f.BodyTruncated {
		return ": the agent cut it at its size cap"
	}
	return ""
}

func (b *backend) since(v any, q *contract.MITMQuery) error {
	s, err := traffic.ParseSince(v, b.r.opts.Now())
	if err != nil {
		return err
	}
	b.tr.mu.Lock()
	start := b.tr.start
	b.tr.mu.Unlock()
	s.Apply(q, start)
	return nil
}

func (b *backend) trafficErr(method string, err error) error {
	return fmt.Errorf("%s: %w", method, err)
}
