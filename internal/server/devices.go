package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/devices"
)

type deviceOutput struct{ Body devices.Device }

type deviceID struct {
	ID string `path:"id"`
}

func (s *Server) registerDevices(api huma.API) {
	tags := []string{"devices"}

	huma.Register(api, huma.Operation{OperationID: "listDevices", Method: http.MethodGet, Path: "/api/v1/devices", Tags: tags, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []devices.Device }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			list, err := s.opts.Devices.List(ctx)
			if err != nil {
				return nil, deviceError(err)
			}
			return &struct{ Body []devices.Device }{list}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "createDevice", Method: http.MethodPost, Path: "/api/v1/devices", Tags: tags, Security: signedIn,
		DefaultStatus: http.StatusCreated,
	},
		func(ctx context.Context, in *struct{ Body devices.Spec }) (*deviceOutput, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			d, err := s.opts.Devices.Create(ctx, in.Body)
			if err != nil {
				return nil, deviceError(err)
			}
			s.count(ctx, "devices.created", 1)
			s.RecordGauges(ctx)
			return &deviceOutput{d}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "getDevice", Method: http.MethodGet, Path: "/api/v1/devices/{id}", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) { return s.opts.Devices.Get(ctx, in.ID) })
		})

	huma.Register(api, huma.Operation{
		OperationID: "updateDevice", Method: http.MethodPatch, Path: "/api/v1/devices/{id}", Tags: tags, Security: signedIn,
		Summary: "Rename a device or change its idle timeout",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Name        string `json:"name,omitempty" minLength:"1" maxLength:"64"`
				IdleTimeout *int64 `json:"idleTimeout,omitempty" minimum:"0" maximum:"86400" doc:"on-demand only: seconds without use before the server puts the device to sleep; 0 never, otherwise at least 60"`
			}
		},
		) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) {
				var d devices.Device
				var err error
				if in.Body.Name == "" && in.Body.IdleTimeout == nil {
					return d, fmt.Errorf("%w: nothing to change", devices.ErrInvalid)
				}
				if in.Body.IdleTimeout != nil {
					if d, err = s.opts.Devices.SetIdleTimeout(ctx, in.ID, time.Duration(*in.Body.IdleTimeout)*time.Second); err != nil {
						return d, err
					}
				}
				if in.Body.Name != "" {
					d, err = s.opts.Devices.Rename(ctx, in.ID, in.Body.Name)
				}
				return d, err
			})
		})

	huma.Register(api, huma.Operation{OperationID: "wakeDevice", Method: http.MethodPost, Path: "/api/v1/devices/{id}/wake", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) {
				before, err := s.opts.Devices.Get(ctx, in.ID)
				if err != nil {
					return before, err
				}
				d, err := s.opts.Devices.Start(ctx, in.ID)
				if err == nil {
					s.countWake(ctx, before, d)
				}
				return d, err
			})
		})

	huma.Register(api, huma.Operation{OperationID: "sleepDevice", Method: http.MethodPost, Path: "/api/v1/devices/{id}/sleep", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) {
				before, err := s.opts.Devices.Get(ctx, in.ID)
				if err != nil {
					return before, err
				}
				d, err := s.opts.Devices.Stop(ctx, in.ID)
				if err == nil {
					s.countOnline(ctx, before)
				}
				return d, err
			})
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteDevice", Method: http.MethodDelete, Path: "/api/v1/devices/{id}", Tags: tags, Security: signedIn,
		Summary: "Delete a device together with its data", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *deviceID) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			before, err := s.opts.Devices.Get(ctx, in.ID)
			if err != nil {
				return nil, deviceError(err)
			}
			if err := s.opts.Devices.Delete(ctx, in.ID); err != nil {
				return nil, deviceError(err)
			}
			s.countOnline(ctx, before)
			s.opts.Activity.Forget(in.ID)
			s.count(ctx, "devices.deleted", 1)
			s.RecordGauges(ctx)
			return nil, nil
		})
}

func (s *Server) device(ctx context.Context, fn func() (devices.Device, error)) (*deviceOutput, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	d, err := fn()
	if err != nil {
		return nil, deviceError(err)
	}
	return &deviceOutput{d}, nil
}

func deviceError(err error) error {
	switch {
	case errors.Is(err, devices.ErrNoRoom), errors.Is(err, devices.ErrNotRunning):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, devices.ErrUnsupported):
		return huma.Error501NotImplemented(err.Error())
	}
	return apiError(err)
}

func (s *Server) count(ctx context.Context, key string, n int64) {
	if err := s.opts.Counters.Add(ctx, key, n); err != nil {
		s.opts.Logger.Warn("counter", "key", key, "err", err)
	}
}

// countWake counts the wake-up of a sleeping on-demand device once per run,
// however many callers woke it at the same time.
func (s *Server) countWake(ctx context.Context, before, after devices.Device) {
	if before.Mode != devices.ModeOnDemand || (before.State != devices.StateStopped && before.State != devices.StateFailed) {
		return
	}
	if after.StartedAt != nil {
		s.wakesMu.Lock()
		dup := s.wakes[after.ID].Equal(*after.StartedAt)
		s.wakes[after.ID] = *after.StartedAt
		s.wakesMu.Unlock()
		if dup {
			return
		}
	}
	s.count(ctx, "devices.wakeups", 1)
}

func (s *Server) idleSlept(ctx context.Context, before devices.Device) {
	s.countOnline(ctx, before)
	s.opts.Activity.Publish(activity.Event{
		Device: before.ID, Actor: activity.Actor{Kind: activity.ActorServer, Name: "Molo"},
		Type: activity.TypePower, Action: "idle-sleep", Status: activity.StatusStopped,
	})
	s.RecordGauges(ctx)
}

func (s *Server) countOnline(ctx context.Context, d devices.Device) {
	if n := s.uptime.take(d.ID, d.StartedAt, s.opts.Now()); n > 0 {
		s.count(ctx, "devices.online_minutes", n)
	}
}

// RecordGauges counts the online minutes of running devices and records the
// device gauges.
func (s *Server) RecordGauges(ctx context.Context) {
	list, err := s.opts.Devices.List(ctx)
	if err != nil {
		s.opts.Logger.Warn("counter gauges", "err", err)
		return
	}
	now := s.opts.Now()
	longest := int64(0)
	ids := map[string]bool{}
	for _, d := range list {
		ids[d.ID] = true
		s.countOnline(ctx, d)
		if d.StartedAt != nil {
			longest = max(longest, int64(now.Sub(*d.StartedAt)/(24*time.Hour)))
		}
	}
	s.uptime.keep(ids)
	for key, v := range map[string]int64{"devices.count": int64(len(list)), "uptime.longest_device_days": longest} {
		if err := s.opts.Counters.Gauge(ctx, key, v); err != nil {
			s.opts.Logger.Warn("counter", "key", key, "err", err)
		}
	}
}
