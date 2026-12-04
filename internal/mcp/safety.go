package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
)

const (
	approvalWait   = 20 * time.Second
	asksPer10Min   = 5
	CodeAppBlocked = "app_blocked"
	CodeAwaiting   = "awaiting_owner"
	CodeDenied     = "denied_by_owner"
	blockedHint    = "the owner blocked agents in this app: its screen is hidden and steps are refused; leave it with molo_do home, or ask the owner"
	approvalHint   = "the owner has not answered yet; call molo_do again with the same steps and approval, and the batch continues from the confirm step"
	deniedHint     = "the owner said no: do not repeat this step or look for another way to do it; tell the user"
	expiredHint    = "the owner did not answer within 10 minutes, so the request is denied; ask again only if the user still wants it"
)

// Blocks is what the server needs of internal/appblock.
type Blocks interface {
	Get(ctx context.Context, device string) (appblock.Blocklist, error)
}

// AttachSafety turns on owner confirmations and the app block list.
func (s *Server) AttachSafety(a *approvals.Store, b Blocks) {
	s.opts.Approvals, s.opts.Blocks = a, b
}

func (s *Server) blockList(ctx context.Context, device string) (appblock.Blocklist, error) {
	if s.opts.Blocks == nil {
		return appblock.Blocklist{}, nil
	}
	return s.opts.Blocks.Get(ctx, device)
}

// blockedApp says which blocked app is in the foreground of the tree, if any.
func blockedApp(l appblock.Blocklist, h contract.UIHierarchy) (pkg, reason string) {
	if r := l.Match(h.Package); r != "" {
		return h.Package, r
	}
	return "", ""
}

func (s *Server) blockedResult(device, pkg, reason string) *sdk.CallToolResult {
	return s.jsonResult(false, map[string]any{
		"ok": false, "device": device, "status": CodeAppBlocked, "app": pkg, "reason": reason, "hint": blockedHint,
	})
}

func blockedText(pkg string) string {
	return fmt.Sprintf("[the foreground app %s is blocked for agents; its screen is hidden]", pkg)
}

func appBlocked(pkg, reason string) *halt {
	return &halt{status: CodeAppBlocked, hint: blockedHint, extra: map[string]any{"app": pkg, "reason": reason}}
}

// callDigest ties an approval to one batch: the same steps on the same
// device by the same token.
func callDigest(token, device string, steps []map[string]any) string {
	data, _ := json.Marshal(steps)
	h := sha256.Sum256(append([]byte(token+"\x00"+device+"\x00"), data...))
	return hex.EncodeToString(h[:12])
}

func parseConfirm(v any) (string, error) {
	text, _ := v.(string)
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > approvals.MaxText {
		return "", fmt.Errorf("confirm takes what you are about to do, 1 to %d characters, e.g. \"Pay 4.99 €\"", approvals.MaxText)
	}
	return text, nil
}

// resume checks the approval an agent passes back and says at which step the
// batch continues.
func (s *Server) resume(c caller, d string, id, digest string) (approvals.Approval, error) {
	if s.opts.Approvals == nil {
		return approvals.Approval{}, errors.New("confirmations are not available on this server")
	}
	a, err := s.opts.Approvals.Get(strings.TrimSpace(id))
	if err != nil {
		return a, fmt.Errorf("approval %s is unknown or too old; run the batch without approval to ask again", id)
	}
	if a.Device != d || a.Token != c.token.ID || a.Call != digest {
		return a, fmt.Errorf("approval %s belongs to another call; repeat the same molo_do (device and steps) it was given for", id)
	}
	return a, nil
}

// confirm asks the owner, or uses the approval the batch resumed with, and
// waits for the answer up to approvalWait within the batch's time.
func (r *run) confirm(ctx context.Context, idx int, st step, ev *activity.Step) error {
	s := r.s
	if s.opts.Approvals == nil {
		return errors.New("confirmations are not available on this server")
	}
	a := r.approval
	r.approval = nil
	if a == nil || a.Step != idx {
		if wait, ok := s.allow(s.limiter(r.c).asks, 1); !ok {
			return &halt{status: "rate_limited", hint: "at most 5 confirmation requests in 10 minutes", extra: map[string]any{"retryAfterMs": wait.Milliseconds()}}
		}
		asked := s.ask(r.c, r.dev.ID, st, r.task, idx, r.digest)
		a = &asked
	}
	ev.Selector = a.ID
	wait := min(s.opts.ApprovalWait, max(r.deadline.Sub(s.opts.Now()), 0))
	got, err := s.opts.Approvals.Wait(ctx, a.ID, wait)
	if err != nil {
		return err
	}
	if h := decided(got); h != nil {
		return h
	}
	if got.Status == approvals.Approved {
		if !s.opts.Approvals.Consume(got.ID) {
			return &halt{status: CodeDenied, hint: "this approval was already used; run the batch without approval to ask again", extra: map[string]any{"approval": got.ID}}
		}
		return nil
	}
	if h := r.halted(); h != nil {
		return h
	}
	return &halt{status: CodeAwaiting, hint: approvalHint, extra: map[string]any{"approval": got.ID, "expiresAt": got.ExpiresAt}}
}

func (s *Server) ask(c caller, device string, st step, task string, idx int, digest string) approvals.Approval {
	kind := "agent"
	if c.script {
		kind = "script"
	}
	a := s.opts.Approvals.Ask(approvals.Ask{
		Device: device, Agent: c.name, AgentKind: kind, Token: c.token.ID, Text: s.mask(st.text), Note: s.mask(st.note),
		Task: task, Step: idx, Call: digest,
	})
	s.opts.Logger.Info("approval.request", "approval", a.ID, "device", device, "token", c.token.ID)
	return a
}

// decided turns an answered request into a halt, nil when approved (and
// used up now) or still pending.
func decided(got approvals.Approval) *halt {
	switch got.Status {
	case approvals.Denied:
		return &halt{status: CodeDenied, hint: deniedHint, extra: map[string]any{"approval": got.ID}}
	case approvals.Expired:
		return &halt{status: CodeDenied, hint: expiredHint, extra: map[string]any{"approval": got.ID, "reason": "expired"}}
	}
	return nil
}

func (s *Server) mask(text string) string {
	if s.opts.Mask == nil {
		return text
	}
	return s.opts.Mask(text)
}

// approvalEvents publishes requests and answers into the device's activity.
func ApprovalEvents(act *activity.Hub) func(approvals.Approval) {
	return func(a approvals.Approval) {
		kind := activity.ActorAgent
		if a.AgentKind == "script" {
			kind = activity.ActorScript
		}
		actor := activity.Actor{Kind: kind, Name: a.Agent, Token: a.Token}
		status := activity.StatusRunning
		switch a.Status {
		case approvals.Approved:
			status, actor = activity.StatusOK, activity.Actor{Kind: activity.ActorOwner, Name: "owner"}
		case approvals.Denied:
			status, actor = activity.StatusFailed, activity.Actor{Kind: activity.ActorOwner, Name: "owner"}
		case approvals.Expired:
			status, actor = activity.StatusFailed, activity.Actor{Kind: activity.ActorServer, Name: "server"}
		}
		act.Publish(activity.Event{
			Device: a.Device, Actor: actor, Type: activity.TypeApproval, Action: a.Status, Approval: a.ID,
			Task: a.Task, Note: a.Text, Status: status,
		})
	}
}
