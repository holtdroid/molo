package devices

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

var ErrStarting = errors.New("the device is still starting")

// Waker is what Await needs of a Client.
type Waker interface {
	Get(ctx context.Context, id string) (Device, error)
	Start(ctx context.Context, id string) (Device, error)
	AgentURL(ctx context.Context, id string) (string, error)
}

type AwaitOptions struct {
	Deadline time.Time
	Poll     time.Duration
	Now      func() time.Time
	HTTP     *http.Client
	OnWake   func(ctx context.Context, before, after Device)
	// Check, when set, can end the wait with its error.
	Check func() error
}

// Await returns the URL and a client of the device's agent, starting a
// stopped or failed device first and waiting for its agent until the
// deadline (ErrStarting).
func Await(ctx context.Context, w Waker, id string, o AwaitOptions) (string, *contract.AgentClient, error) {
	o.Poll = cmp.Or(o.Poll, 250*time.Millisecond)
	if o.Now == nil {
		o.Now = time.Now
	}
	waited, started := false, false
	for {
		raw, err := w.AgentURL(ctx, id)
		switch {
		case err == nil:
			a := contract.NewAgentClient(raw, o.HTTP)
			if !waited {
				return raw, a, nil
			}
			if _, err := a.Status(ctx); err == nil {
				return raw, a, nil
			}
		case !errors.Is(err, ErrNotRunning):
			return "", nil, err
		default:
			waited = true
			cur, err := w.Get(ctx, id)
			if err != nil {
				return "", nil, err
			}
			switch {
			case cur.State == StateFailed && started:
				return "", nil, fmt.Errorf("the device failed to start: %s", cmp.Or(cur.Reason, "no reason given"))
			case !started && (cur.State == StateStopped || cur.State == StateFailed):
				after, err := w.Start(ctx, id)
				if err != nil {
					return "", nil, fmt.Errorf("waking the device: %w", err)
				}
				started = true
				if o.OnWake != nil {
					o.OnWake(ctx, cur, after)
				}
			}
		}
		if o.Check != nil {
			if err := o.Check(); err != nil {
				return "", nil, err
			}
		}
		if o.Now().Add(o.Poll).After(o.Deadline) {
			return "", nil, ErrStarting
		}
		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-time.After(o.Poll):
		}
	}
}
