// Package notify keeps the agents' notifications: the "Agents" inbox of the
// web panel, fed by molo_studio notify and notify() in scripts, with rate
// limits per sender, muted senders and 90 days of history.
package notify

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
)

const (
	MaxTitle      = 80
	MaxBody       = 1 << 10
	MaxActions    = 3
	MaxLabel      = 40
	Retention     = 90 * 24 * time.Hour
	PerHour       = 10
	ActionPer10m  = 5
	DefaultLimit  = 100
	MaxLimit      = 500
	LevelInfo     = "info"
	LevelSuccess  = "success"
	LevelWarning  = "warning"
	LevelAction   = "action"
	SenderToken   = "token"
	SenderScript  = "script"
	ActOpenCard   = "open-card"
	ActRunScript  = "run-script"
	ActOpenDevice = "open-device"
	ActOpenTask   = "open-task"
)

var (
	ErrInvalid  = errors.New("notify: invalid")
	ErrNotFound = errors.New("notify: not found")
	ErrMuted    = errors.New("notify: the owner muted this sender")
	ErrLimited  = errors.New("notify: rate limited")
)

var (
	levels     = []string{LevelInfo, LevelSuccess, LevelWarning, LevelAction}
	actions    = []string{ActOpenCard, ActRunScript, ActOpenDevice, ActOpenTask}
	refPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	imageRe    = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	linkRe     = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	autoLinkRe = regexp.MustCompile(`<[a-zA-Z][a-zA-Z0-9+.-]*:[^>\s]*>`)
	urlRe      = regexp.MustCompile(`(?i)\b(?:https?|ftp|file|data|javascript|intent|mailto|tel):[^\s)]*|\bwww\.[^\s)]+`)
)

type AgentAction struct {
	Kind  string `json:"kind" enum:"open-card,run-script,open-device,open-task"`
	Ref   string `json:"ref" doc:"card id, script slug, device id or task id"`
	Label string `json:"label,omitempty" maxLength:"40"`
}

type AgentNotification struct {
	ID         string        `json:"id"`
	Sender     string        `json:"sender" doc:"the MCP token's name or the script's slug"`
	SenderKind string        `json:"senderKind" enum:"token,script"`
	Title      string        `json:"title"`
	Body       string        `json:"body,omitempty" doc:"markdown without links or images"`
	Level      string        `json:"level" enum:"info,success,warning,action"`
	Task       string        `json:"task,omitempty"`
	Actions    []AgentAction `json:"actions"`
	CreatedAt  time.Time     `json:"createdAt"`
	ReadAt     *time.Time    `json:"readAt,omitempty"`
}

type Input struct {
	Sender     string
	SenderKind string
	Title      string
	Body       string
	Level      string
	Task       string
	Actions    []AgentAction
}

type Options struct {
	DB     *db.DB
	Now    func() time.Time
	Mask   func(string) string
	OnSend func(AgentNotification)
}

type Store struct{ opts Options }

func New(opts Options) *Store {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Mask == nil {
		opts.Mask = func(s string) string { return s }
	}
	return &Store{opts: opts}
}

// Body strips links, images and bare URLs from markdown.
func Body(s string) string {
	s = imageRe.ReplaceAllString(s, "$1")
	s = linkRe.ReplaceAllString(s, "$1")
	s = autoLinkRe.ReplaceAllString(s, "")
	return strings.TrimSpace(urlRe.ReplaceAllString(s, "[link removed]"))
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func (s *Store) Send(ctx context.Context, in Input) (AgentNotification, error) {
	n := AgentNotification{
		Sender: strings.TrimSpace(in.Sender), SenderKind: in.SenderKind, Level: cmp.Or(in.Level, LevelInfo),
		Title: strings.Join(strings.Fields(clean(in.Title)), " "), Body: Body(clean(in.Body)), Task: strings.TrimSpace(in.Task), Actions: []AgentAction{},
	}
	switch {
	case n.Sender == "" || !slices.Contains([]string{SenderToken, SenderScript}, n.SenderKind):
		return n, fmt.Errorf("%w: sender", ErrInvalid)
	case n.Title == "" || utf8.RuneCountInString(n.Title) > MaxTitle:
		return n, fmt.Errorf("%w: title: 1 to %d characters", ErrInvalid, MaxTitle)
	case len(n.Body) > MaxBody:
		return n, fmt.Errorf("%w: body: at most %d bytes", ErrInvalid, MaxBody)
	case !slices.Contains(levels, n.Level):
		return n, fmt.Errorf("%w: level: %s", ErrInvalid, strings.Join(levels, ", "))
	case n.Task != "" && !refPattern.MatchString(n.Task):
		return n, fmt.Errorf("%w: task: a task id t_…", ErrInvalid)
	case len(in.Actions) > MaxActions:
		return n, fmt.Errorf("%w: at most %d actions", ErrInvalid, MaxActions)
	}
	for _, a := range in.Actions {
		a.Label = strings.Join(strings.Fields(clean(a.Label)), " ")
		switch {
		case !slices.Contains(actions, a.Kind):
			return n, fmt.Errorf("%w: action kind %q: %s", ErrInvalid, a.Kind, strings.Join(actions, ", "))
		case !refPattern.MatchString(a.Ref):
			return n, fmt.Errorf("%w: action ref %q: an id or slug", ErrInvalid, a.Ref)
		case utf8.RuneCountInString(a.Label) > MaxLabel:
			return n, fmt.Errorf("%w: action label: at most %d characters", ErrInvalid, MaxLabel)
		}
		n.Actions = append(n.Actions, a)
	}
	n.Title, n.Body = s.opts.Mask(n.Title), s.opts.Mask(n.Body)
	for i := range n.Actions {
		n.Actions[i].Label = s.opts.Mask(n.Actions[i].Label)
	}
	muted, err := s.opts.DB.AgentSenderMuted(ctx, n.Sender)
	if err != nil {
		return n, err
	}
	if muted > 0 {
		return n, ErrMuted
	}
	now := s.opts.Now().UTC()
	sent, err := s.opts.DB.CountSenderNotifications(ctx, db.CountSenderNotificationsParams{Sender: n.Sender, CreatedAt: now.Add(-time.Hour)})
	if err != nil {
		return n, err
	}
	if sent >= PerHour {
		return n, fmt.Errorf("%w: %d notifications an hour per sender", ErrLimited, PerHour)
	}
	if n.Level == LevelAction {
		sent, err := s.opts.DB.CountSenderActionNotifications(ctx, db.CountSenderActionNotificationsParams{Sender: n.Sender, CreatedAt: now.Add(-10 * time.Minute)})
		if err != nil {
			return n, err
		}
		if sent >= ActionPer10m {
			return n, fmt.Errorf("%w: %d action notifications in 10 minutes per sender", ErrLimited, ActionPer10m)
		}
	}
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	n.ID, n.CreatedAt = "n_"+hex.EncodeToString(idb), now
	acts, _ := json.Marshal(n.Actions)
	if err := s.opts.DB.CreateAgentNotification(ctx, db.CreateAgentNotificationParams{
		ID: n.ID, Sender: n.Sender, SenderKind: n.SenderKind, Title: n.Title, Body: n.Body, Level: n.Level, Task: n.Task,
		Actions: string(acts), CreatedAt: now,
	}); err != nil {
		return n, err
	}
	if err := s.opts.DB.PruneAgentNotifications(ctx, now.Add(-Retention)); err != nil {
		return n, err
	}
	if s.opts.OnSend != nil {
		s.opts.OnSend(n)
	}
	return n, nil
}

type AgentInbox struct {
	Unread        int64               `json:"unread"`
	Notifications []AgentNotification `json:"notifications" doc:"newest first"`
	Muted         []string            `json:"muted" doc:"senders whose notifications are refused"`
}

// List is the newest notifications with the unread count; text is masked
// again for secrets saved after the notification.
func (s *Store) List(ctx context.Context, limit int) (AgentInbox, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	now := s.opts.Now().UTC()
	if err := s.opts.DB.PruneAgentNotifications(ctx, now.Add(-Retention)); err != nil {
		return AgentInbox{}, err
	}
	rows, err := s.opts.DB.ListAgentNotifications(ctx, int64(min(limit, MaxLimit)))
	if err != nil {
		return AgentInbox{}, err
	}
	out := AgentInbox{Notifications: make([]AgentNotification, 0, len(rows)), Muted: []string{}}
	for _, r := range rows {
		n := AgentNotification{
			ID: r.ID, Sender: r.Sender, SenderKind: r.SenderKind, Title: s.opts.Mask(r.Title), Body: s.opts.Mask(r.Body), Level: r.Level,
			Task: r.Task, CreatedAt: r.CreatedAt.UTC(), ReadAt: r.ReadAt, Actions: []AgentAction{},
		}
		_ = json.Unmarshal([]byte(r.Actions), &n.Actions)
		for i := range n.Actions {
			n.Actions[i].Label = s.opts.Mask(n.Actions[i].Label)
		}
		out.Notifications = append(out.Notifications, n)
	}
	if out.Unread, err = s.opts.DB.CountUnreadAgentNotifications(ctx); err != nil {
		return AgentInbox{}, err
	}
	mutes, err := s.opts.DB.ListAgentMutes(ctx)
	if err != nil {
		return AgentInbox{}, err
	}
	for _, m := range mutes {
		out.Muted = append(out.Muted, m.Sender)
	}
	return out, nil
}

// Read marks the notifications read; no ids is all of them.
func (s *Store) Read(ctx context.Context, ids []string) (int64, error) {
	now := s.opts.Now().UTC()
	if len(ids) == 0 {
		return s.opts.DB.ReadAllAgentNotifications(ctx, &now)
	}
	var n int64
	for _, id := range ids {
		c, err := s.opts.DB.ReadAgentNotification(ctx, db.ReadAgentNotificationParams{ReadAt: &now, ID: id})
		if err != nil {
			return n, err
		}
		n += c
	}
	return n, nil
}

// Clear deletes the notifications; no ids is all of them.
func (s *Store) Clear(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return s.opts.DB.DeleteAllAgentNotifications(ctx)
	}
	var n int64
	for _, id := range ids {
		c, err := s.opts.DB.DeleteAgentNotification(ctx, id)
		if err != nil {
			return n, err
		}
		n += c
	}
	return n, nil
}

func (s *Store) Mute(ctx context.Context, sender string, on bool) error {
	sender = strings.TrimSpace(sender)
	if sender == "" || utf8.RuneCountInString(sender) > 100 {
		return fmt.Errorf("%w: sender", ErrInvalid)
	}
	if on {
		return s.opts.DB.MuteAgentSender(ctx, db.MuteAgentSenderParams{Sender: sender, MutedAt: s.opts.Now().UTC()})
	}
	n, err := s.opts.DB.UnmuteAgentSender(ctx, sender)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
