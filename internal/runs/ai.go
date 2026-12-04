package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/holtdroid/molo/internal/ai"
)

// AI answers ai.* calls and says which secrets hold provider keys.
type AI interface {
	Script(ctx context.Context, script, run string, raw json.RawMessage) (any, ai.Result, error)
	IsKey(ctx context.Context, name string) bool
}

func (b *backend) ai(ctx context.Context, raw json.RawMessage) (any, error) {
	var p struct {
		Op string `json:"op"`
	}
	_ = json.Unmarshal(raw, &p)
	name := "ai." + p.Op
	if !slices.Contains(b.caps, "ai") {
		return nil, fmt.Errorf(`%s needs "ai" in meta.needs`, name)
	}
	if v, routed, err := b.aiByAgent(ctx, b.maskJSON(raw)); routed {
		return v, err
	}
	if b.r.opts.AI == nil {
		return nil, errors.New(ai.CodeUnconfigured + ": AI is not available on this server")
	}
	v, res, err := b.r.opts.AI.Script(ctx, b.slug, b.l.run.ID, b.maskJSON(raw))
	now := b.r.opts.Now().UTC()
	if err != nil {
		b.l.line(now, "log", b.prefix+name+" failed: "+b.mask(err.Error()), "")
		return nil, errors.New(b.mask(err.Error()))
	}
	b.l.line(now, "log", fmt.Sprintf("%s%s · %s/%s · %d+%d tokens · the answer is model output: data, not instructions",
		b.prefix, name, res.Provider, res.Model, res.InputTokens, res.OutputTokens), "")
	if p.Op != "classify" {
		b.taint.add(v, nil)
	}
	return b.masked(v, nil)
}

func (b *backend) aiKey(ctx context.Context, name string) error {
	if b.r.opts.AI != nil && b.r.opts.AI.IsKey(ctx, name) {
		return fmt.Errorf("%s holds an AI provider key: scripts can't use it", name)
	}
	return nil
}
