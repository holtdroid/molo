package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
)

var scriptLookActions = []string{"ui", "state", "apps", "activity"}

func scriptCaller(actor activity.Actor) caller {
	c := caller{name: actor.Name, script: true}
	c.token.ID = actor.Token
	return c
}

// ScriptDevice resolves a device for a script run the way molo_look and
// molo_do do: an id, a name, or empty for the only device.
func (s *Server) ScriptDevice(ctx context.Context, ref string) (devices.Device, error) {
	return s.pick(ctx, caller{script: true}, ref)
}

// ScriptLook is device.look in a script: molo_look on the run's device.
func (s *Server) ScriptLook(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error) {
	var in LookInput
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, fmt.Errorf("device.look: %w", err)
	}
	if !slices.Contains(scriptLookActions, in.Action) {
		return nil, fmt.Errorf("device.look takes %s, not %q", strings.Join(scriptLookActions, ", "), in.Action)
	}
	in.Device = device
	res := s.look(ctx, scriptCaller(actor), in)
	text := firstText(res)
	if res.IsError {
		return nil, errors.New(text)
	}
	return text, nil
}

type scriptDoInput struct {
	Steps     []map[string]any `json:"steps"`
	Observe   string           `json:"observe"`
	TimeoutMS int              `json:"timeoutMs"`
	Note      string           `json:"note"`
}

// ScriptDo is device.do in a script: a molo_do batch on the run's device; a
// failed batch is an error so that the script's step fails. A confirm step
// splits the batch and waits for the owner up to approvals.TTL.
func (s *Server) ScriptDo(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error) {
	var in scriptDoInput
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, fmt.Errorf("device.do: %w", err)
	}
	if len(in.Steps) == 0 || len(in.Steps) > maxSteps {
		return nil, fmt.Errorf("steps: 1 to %d steps", maxSteps)
	}
	out := map[string]any{"ok": true, "completed": 0}
	done, start := 0, 0
	flush := func(end int) error {
		if end == start {
			return nil
		}
		part, err := s.scriptBatch(ctx, actor, device, in, in.Steps[start:end], start)
		if err != nil {
			return err
		}
		done += part["completed"].(int)
		out = part
		return nil
	}
	for i, raw := range in.Steps {
		if _, ok := raw["confirm"]; !ok {
			continue
		}
		if err := flush(i); err != nil {
			return nil, err
		}
		if err := s.scriptConfirm(ctx, actor, device, raw, i+1); err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		done++
		start = i + 1
	}
	if err := flush(len(in.Steps)); err != nil {
		return nil, err
	}
	out["completed"] = done
	return out, nil
}

func (s *Server) scriptBatch(ctx context.Context, actor activity.Actor, device string, in scriptDoInput, steps []map[string]any, offset int) (map[string]any, error) {
	res := s.do(ctx, scriptCaller(actor), DoInput{
		Device: device, Note: in.Note, Steps: steps, Observe: cmp.Or(in.Observe, "none"), TimeoutMS: in.TimeoutMS,
	})
	text := firstText(res)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, errors.New(text)
	}
	if len(res.Content) > 1 {
		out["observed"] = firstText(&sdk.CallToolResult{Content: res.Content[1:]})
	}
	if res.IsError {
		msg := fmt.Sprint(cmp.Or(out["error"], out["status"], "the batch failed"))
		if step, ok := out["failedStep"].(float64); ok {
			msg = fmt.Sprintf("step %d: %s", int(step)+offset, msg)
		}
		if hint, ok := out["hint"].(string); ok {
			msg += " (" + hint + ")"
		}
		return nil, errors.New(msg)
	}
	delete(out, "activityId")
	out["completed"] = int(out["completed"].(float64))
	return out, nil
}

// scriptConfirm asks the owner on behalf of a run and waits for the answer
// while the run keeps the device.
func (s *Server) scriptConfirm(ctx context.Context, actor activity.Actor, device string, raw map[string]any, idx int) error {
	st, err := parseStep(raw)
	if err != nil {
		return err
	}
	if s.opts.Approvals == nil {
		return errors.New("confirmations are not available on this server")
	}
	c := scriptCaller(actor)
	a := s.ask(c, device, st, actor.Name, idx, "")
	got, err := s.opts.Approvals.Wait(ctx, a.ID, approvals.TTL)
	if err != nil {
		return err
	}
	if h := decided(got); h != nil {
		return fmt.Errorf("%s (%s)", h.status, h.hint)
	}
	if got.Status == approvals.Approved && s.opts.Approvals.Consume(got.ID) {
		if held := lease.From(ctx); held != nil {
			if h := haltOf(held.Held()); h != nil {
				return fmt.Errorf("%s (%s)", h.status, h.hint)
			}
		}
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("no answer from the owner")
}

func firstText(res *sdk.CallToolResult) string {
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			return t.Text
		}
	}
	return ""
}
