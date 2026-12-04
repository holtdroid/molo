package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/vars"
)

// stage runs another script inside this run: the same device, lease and
// commit, its needs cut to the caller's, its lines in the same log.
func (b *backend) stage(ctx context.Context, raw json.RawMessage) (any, error) {
	var p struct {
		Slug   string          `json:"slug"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("stage: %w", err)
	}
	if len(p.Params) == 0 || string(p.Params) == "null" {
		p.Params = json.RawMessage("{}")
	}
	var obj map[string]any
	if len(p.Params) > maxParams || json.Unmarshal(p.Params, &obj) != nil {
		return nil, fmt.Errorf("stage %s: params is a JSON object up to %d bytes", p.Slug, maxParams)
	}
	if b.taint.has(p.Slug) {
		return nil, fmt.Errorf("stage: %q came from a model's answer: pass the slug as a string literal", clip(p.Slug, 60))
	}
	chain := append(slices.Clone(b.chain), b.slug)
	switch {
	case b.level >= studio.MaxStageDepth:
		return nil, fmt.Errorf("stage %s: stages nest at most %d deep (%s)", p.Slug, studio.MaxStageDepth, strings.Join(chain, " → "))
	case slices.Contains(chain, p.Slug):
		return nil, fmt.Errorf("stage %s: a cycle (%s → %s)", p.Slug, strings.Join(chain, " → "), p.Slug)
	case !slices.Contains(b.meta.Stages, p.Slug):
		return nil, fmt.Errorf("stage %s: not in meta.stages of %s; call stage with the slug as a string literal and save again", p.Slug, b.slug)
	}
	if err := b.gate(ctx); err != nil {
		return nil, err
	}
	run := b.l.snapshot()
	sc, bundle, err := b.r.opts.Studio.Bundle(p.Slug, run.Rev)
	if err != nil {
		return nil, fmt.Errorf("stage %s: %w", p.Slug, err)
	}
	if bundle == "" {
		return nil, fmt.Errorf("stage %s has no bundle; save it again", p.Slug)
	}
	timeout := scripthost.DefaultTimeout
	if sc.Meta.Timeout > 0 {
		timeout = time.Duration(sc.Meta.Timeout) * time.Second
	}
	if dl, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(dl))
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("stage %s: the run is out of time", p.Slug)
	}
	b.mu.Lock()
	values := slices.Clone(b.values)
	b.mu.Unlock()
	child := &backend{
		r: b.r, l: b.l, lease: b.lease, slug: sc.Slug, level: b.level + 1, chain: chain, prefix: b.prefix + "[" + sc.Slug + "] ",
		actor: activity.Actor{Kind: activity.ActorScript, Name: sc.Slug + " · stage of " + b.slug, Token: b.actor.Token},
		caps:  needs(sc.Meta.Needs, b.caps), wallet: b.wallet, meta: sc.Meta, whys: map[float64]string{}, values: values, masker: vars.NewMasker(values),
		tr: b.tr, taint: b.taint,
	}
	started := b.r.opts.Now().UTC()
	b.l.mu.Lock()
	idx := len(b.l.run.Stages)
	b.l.run.Stages = append(b.l.run.Stages, Stage{Slug: sc.Slug, Depth: child.level, Status: StatusRun, StartedAt: started})
	b.l.mu.Unlock()
	b.l.line(started, "log", b.prefix+"stage "+sc.Slug+" started", "")
	b.r.publish(activity.Event{Device: run.Device, Actor: child.actor, Type: activity.TypeCall, Tool: "script", Action: sc.Slug, Task: sc.Meta.Name, Status: activity.StatusRunning})

	res := scripthost.Run(ctx, scripthost.Options{
		Command: b.r.opts.Command, Bundle: bundle, Params: p.Params, Timeout: timeout, MaxCalls: b.r.opts.MaxCalls, Backend: child,
	})
	child.mu.Lock()
	learned := slices.Clone(child.values[len(values):])
	child.mu.Unlock()
	if len(learned) > 0 {
		b.remember(learned...)
	}
	finished := b.r.opts.Now().UTC()
	st := Stage{Slug: sc.Slug, Depth: child.level, Status: StatusOK, Reason: res.Reason, Error: clip(child.mask(res.Error), maxError), Result: child.maskJSON(res.Value), StartedAt: started, FinishedAt: &finished}
	if res.Error != "" || res.Reason != "" {
		st.Status = StatusError
	}
	b.l.mu.Lock()
	if idx < len(b.l.run.Stages) {
		b.l.run.Stages[idx] = st
	}
	b.l.mu.Unlock()
	status := activity.StatusOK
	text := "stage " + sc.Slug + " finished"
	if st.Status == StatusError {
		status, text = activity.StatusFailed, "stage "+sc.Slug+" failed: "+st.Error
	}
	b.l.line(finished, "log", b.prefix+text, "")
	b.r.publish(activity.Event{
		Device: run.Device, Actor: child.actor, Type: activity.TypeCall, Tool: "script", Action: sc.Slug, Task: sc.Meta.Name, Status: status,
		Error: st.Error, MS: finished.Sub(started).Milliseconds(),
	})
	if st.Status == StatusError {
		return nil, errors.New(text)
	}
	if len(st.Result) == 0 {
		return nil, nil
	}
	return st.Result, nil
}

func (b *backend) notify(ctx context.Context, raw json.RawMessage) (any, error) {
	if b.r.opts.Notify == nil {
		return nil, errors.New("notifications are not available on this server")
	}
	var p struct {
		Title   string               `json:"title"`
		Body    string               `json:"body"`
		Level   string               `json:"level"`
		Task    string               `json:"task"`
		Actions []notify.AgentAction `json:"actions"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}
	for i := range p.Actions {
		p.Actions[i].Label = b.mask(p.Actions[i].Label)
	}
	n, err := b.r.opts.Notify.Send(ctx, notify.Input{
		Sender: b.slug, SenderKind: notify.SenderScript, Title: b.mask(p.Title), Body: b.mask(p.Body), Level: p.Level, Task: p.Task, Actions: p.Actions,
	})
	if err != nil {
		return nil, errors.New(b.mask(err.Error()))
	}
	b.l.line(n.CreatedAt, "log", b.prefix+"notified the owner: "+n.Title, "")
	return nil, nil
}
