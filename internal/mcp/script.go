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
	"github.com/holtdroid/molo/internal/devices"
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
	return s.pick(ctx, ref)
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
// failed batch is an error so that the script's step fails.
func (s *Server) ScriptDo(ctx context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error) {
	var in scriptDoInput
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, fmt.Errorf("device.do: %w", err)
	}
	res := s.do(ctx, scriptCaller(actor), DoInput{
		Device: device, Note: in.Note, Steps: in.Steps, Observe: cmp.Or(in.Observe, "none"), TimeoutMS: in.TimeoutMS,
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
		if step, ok := out["failedStep"]; ok {
			msg = fmt.Sprintf("step %v: %s", step, msg)
		}
		if hint, ok := out["hint"].(string); ok {
			msg += " (" + hint + ")"
		}
		return nil, errors.New(msg)
	}
	delete(out, "activityId")
	return out, nil
}

func firstText(res *sdk.CallToolResult) string {
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			return t.Text
		}
	}
	return ""
}
