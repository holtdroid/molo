package notify_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/notify"
)

func setup(t *testing.T) (*notify.Store, *time.Time, *[]notify.AgentNotification) {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var sent []notify.AgentNotification
	s := notify.New(notify.Options{
		DB: d, Now: func() time.Time { return now }, Mask: func(s string) string { return strings.ReplaceAll(s, "hunter2", "***") },
		OnSend: func(n notify.AgentNotification) { sent = append(sent, n) },
	})
	return s, &now, &sent
}

func TestBody(t *testing.T) {
	tests := []struct{ in, want string }{
		{"**Done**: 3 promos", "**Done**: 3 promos"},
		{"see [the offer](https://example.dev/x)", "see the offer"},
		{"![qr](data:image/png;base64,xx) code", "qr code"},
		{"go to https://example.dev/login now", "go to [link removed] now"},
		{"<https://example.dev> or www.example.dev", "or [link removed]"},
		{"call tel:+100", "call [link removed]"},
	}
	for _, tt := range tests {
		if got := notify.Body(tt.in); got != tt.want {
			t.Errorf("Body(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSendValidates(t *testing.T) {
	ctx := context.Background()
	s, _, _ := setup(t)
	ok := notify.Input{Sender: "Claude", SenderKind: notify.SenderToken, Title: "Done"}
	for name, mod := range map[string]func(*notify.Input){
		"no title":     func(in *notify.Input) { in.Title = " " },
		"long title":   func(in *notify.Input) { in.Title = strings.Repeat("x", 81) },
		"long body":    func(in *notify.Input) { in.Body = strings.Repeat("x", 1025) },
		"level":        func(in *notify.Input) { in.Level = "urgent" },
		"no sender":    func(in *notify.Input) { in.Sender = "" },
		"sender kind":  func(in *notify.Input) { in.SenderKind = "owner" },
		"action kind":  func(in *notify.Input) { in.Actions = []notify.AgentAction{{Kind: "open-url", Ref: "x"}} },
		"action ref":   func(in *notify.Input) { in.Actions = []notify.AgentAction{{Kind: notify.ActOpenTask, Ref: "../x"}} },
		"many actions": func(in *notify.Input) { in.Actions = make([]notify.AgentAction, 4) },
		"task":         func(in *notify.Input) { in.Task = "t 1" },
	} {
		t.Run(name, func(t *testing.T) {
			in := ok
			mod(&in)
			if _, err := s.Send(ctx, in); !errors.Is(err, notify.ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestInbox(t *testing.T) {
	ctx := context.Background()
	s, now, sent := setup(t)
	n, err := s.Send(ctx, notify.Input{
		Sender: "promo", SenderKind: notify.SenderScript, Title: "Code\x07 hunter2 ready", Body: "PIN hunter2, see https://example.dev",
		Level: notify.LevelAction, Task: "t_5b1e0c9a7d21", Actions: []notify.AgentAction{{Kind: notify.ActRunScript, Ref: "promo", Label: "Run hunter2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Code *** ready" || n.Body != "PIN ***, see [link removed]" || n.Actions[0].Label != "Run ***" || !strings.HasPrefix(n.ID, "n_") {
		t.Fatalf("sent %+v", n)
	}
	if len(*sent) != 1 || (*sent)[0].ID != n.ID {
		t.Fatalf("hook got %+v", *sent)
	}
	*now = now.Add(time.Minute)
	second, err := s.Send(ctx, notify.Input{Sender: "Claude", SenderKind: notify.SenderToken, Title: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := s.List(ctx, 0)
	if err != nil || inbox.Unread != 2 || len(inbox.Notifications) != 2 || inbox.Notifications[0].ID != second.ID || inbox.Notifications[1].Level != "action" {
		t.Fatalf("inbox %+v, %v", inbox, err)
	}
	if c, _ := s.Read(ctx, []string{n.ID, n.ID}); c != 1 {
		t.Fatalf("read %d", c)
	}
	if inbox, _ = s.List(ctx, 0); inbox.Unread != 1 || inbox.Notifications[1].ReadAt == nil {
		t.Fatalf("after read %+v", inbox)
	}
	if c, _ := s.Read(ctx, nil); c != 1 {
		t.Fatalf("read all %d", c)
	}
	if c, _ := s.Clear(ctx, []string{second.ID}); c != 1 {
		t.Fatalf("clear %d", c)
	}
	if inbox, _ = s.List(ctx, 0); inbox.Unread != 0 || len(inbox.Notifications) != 1 {
		t.Fatalf("after clear %+v", inbox)
	}
	*now = now.Add(notify.Retention + time.Hour)
	if inbox, _ = s.List(ctx, 0); len(inbox.Notifications) != 0 {
		t.Fatalf("after 90 days %+v", inbox)
	}
	if _, err := s.Send(ctx, notify.Input{Sender: "x", SenderKind: notify.SenderToken, Title: "y"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clear(ctx, nil); c != 1 {
		t.Fatalf("clear all %d", c)
	}
}

func TestLimitsAndMutes(t *testing.T) {
	ctx := context.Background()
	s, now, _ := setup(t)
	send := func(sender, level string) error {
		_, err := s.Send(ctx, notify.Input{Sender: sender, SenderKind: notify.SenderToken, Title: "t", Level: level})
		return err
	}
	for i := range notify.ActionPer10m {
		if err := send("a", notify.LevelAction); err != nil {
			t.Fatalf("action %d: %v", i, err)
		}
	}
	if err := send("a", notify.LevelAction); !errors.Is(err, notify.ErrLimited) {
		t.Fatalf("sixth action: %v", err)
	}
	for range notify.PerHour - notify.ActionPer10m {
		if err := send("a", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := send("a", ""); !errors.Is(err, notify.ErrLimited) {
		t.Fatalf("eleventh: %v", err)
	}
	if err := send("b", ""); err != nil {
		t.Fatalf("another sender: %v", err)
	}
	*now = now.Add(time.Hour)
	if err := send("a", ""); err != nil {
		t.Fatalf("an hour later: %v", err)
	}
	if err := s.Mute(ctx, "b", true); err != nil {
		t.Fatal(err)
	}
	if err := send("b", ""); !errors.Is(err, notify.ErrMuted) {
		t.Fatalf("muted: %v", err)
	}
	if inbox, _ := s.List(ctx, 0); len(inbox.Muted) != 1 || inbox.Muted[0] != "b" {
		t.Fatalf("muted list %+v", inbox.Muted)
	}
	if err := s.Mute(ctx, "b", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Mute(ctx, "b", false); !errors.Is(err, notify.ErrNotFound) {
		t.Fatalf("unmute again: %v", err)
	}
	if err := send("b", ""); err != nil {
		t.Fatalf("unmuted: %v", err)
	}
}
