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
		Summary: "Rename a device or change its idle timeout, screen-off or economy mode",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Name        string `json:"name,omitempty" minLength:"1" maxLength:"64"`
				IdleTimeout *int64 `json:"idleTimeout,omitempty" minimum:"0" maximum:"86400" doc:"on-demand only: seconds without use before the server puts the device to sleep; 0 never, otherwise at least 60"`
				ScreenOff   *bool  `json:"screenOff,omitempty" doc:"turn the screen off 30 s after the last viewer leaves"`
				Economy     *bool  `json:"economy,omitempty" doc:"a 1.5 GiB memory limit from the next start and Android's animations off"`
			}
		},
		) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) {
				var d devices.Device
				var err error
				if in.Body.Name == "" && in.Body.IdleTimeout == nil && in.Body.ScreenOff == nil && in.Body.Economy == nil {
					return d, fmt.Errorf("%w: nothing to change", devices.ErrInvalid)
				}
				if in.Body.IdleTimeout != nil {
					if d, err = s.opts.Devices.SetIdleTimeout(ctx, in.ID, time.Duration(*in.Body.IdleTimeout)*time.Second); err != nil {
						return d, err
					}
				}
				if in.Body.ScreenOff != nil {
					if d, err = s.opts.Devices.SetScreenOff(ctx, in.ID, *in.Body.ScreenOff); err != nil {
						return d, err
					}
				}
				if in.Body.Economy != nil {
					if d, err = s.opts.Devices.SetEconomy(ctx, in.ID, *in.Body.Economy); err != nil {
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
			s.opts.Leases.Forget(in.ID)
			if s.opts.Traffic != nil {
				s.opts.Traffic.Forget(ctx, in.ID)
			}
			if err := s.opts.Home.Delete(ctx, in.ID); err != nil {
				s.opts.Logger.Warn("home screen layout not deleted", "device", in.ID, "err", err)
			}
			if s.opts.AppBlocks != nil {
				if err := s.opts.AppBlocks.Forget(ctx, in.ID); err != nil {
					s.opts.Logger.Warn("app block list not deleted", "device", in.ID, "err", err)
				}
			}
			s.count(ctx, "devices.deleted", 1)
			s.RecordGauges(ctx)
			return nil, nil
		})
}

type snapshotPath struct {
	ID       string `path:"id"`
	Snapshot string `path:"snapshot"`
}

type snapshotRequest struct {
	Label string `json:"label,omitempty" maxLength:"64"`
	Sleep bool   `json:"sleep,omitempty" doc:"put a running device to sleep first; without it a running device answers 409"`
}

type restoreRequest struct {
	Sleep bool `json:"sleep,omitempty" doc:"put a running device to sleep first; without it a running device answers 409"`
}

func (s *Server) registerSnapshots(api huma.API) {
	tags := []string{"snapshots"}

	huma.Register(api, huma.Operation{
		OperationID: "listSnapshots", Method: http.MethodGet, Path: "/api/v1/devices/{id}/snapshots", Tags: tags, Security: signedIn,
		Summary: "The device's snapshots, oldest first",
	},
		func(ctx context.Context, in *deviceID) (*struct{ Body []devices.Snapshot }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			list, err := s.opts.Devices.Snapshots(ctx, in.ID)
			if err != nil {
				return nil, deviceError(err)
			}
			return &struct{ Body []devices.Snapshot }{list}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "createSnapshot", Method: http.MethodPost, Path: "/api/v1/devices/{id}/snapshots", Tags: tags, Security: signedIn,
		DefaultStatus: http.StatusCreated,
		Summary:       "Take a snapshot of the sleeping device's data",
		Description:   "The copy may take minutes; the request waits for it. A running device answers 409 unless sleep is set, and then stays asleep.",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body *snapshotRequest
		},
		) (*struct{ Body devices.Snapshot }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			label, sleep := "", false
			if in.Body != nil {
				label, sleep = in.Body.Label, in.Body.Sleep
			}
			var snap devices.Snapshot
			err := s.whileAsleep(ctx, in.ID, func() error {
				var err error
				snap, err = s.opts.Devices.CreateSnapshot(ctx, in.ID, label, sleep)
				return err
			})
			if err != nil {
				return nil, err
			}
			s.count(ctx, "snapshots.created", 1)
			return &struct{ Body devices.Snapshot }{snap}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "restoreSnapshot", Method: http.MethodPost, Path: "/api/v1/devices/{id}/snapshots/{snapshot}/restore", Tags: tags,
		Security: signedIn,
		Summary:  "Replace the sleeping device's data with a snapshot's; needs a recent sign-in",
		Description: "The current data is lost unless it has a snapshot of its own. A running device answers 409 unless sleep is set; " +
			"the device stays asleep afterwards.",
	},
		func(ctx context.Context, in *struct {
			ID       string `path:"id"`
			Snapshot string `path:"snapshot"`
			Body     *restoreRequest
		},
		) (*deviceOutput, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			var d devices.Device
			err := s.whileAsleep(ctx, in.ID, func() error {
				var err error
				d, err = s.opts.Devices.RestoreSnapshot(ctx, in.ID, in.Snapshot, in.Body != nil && in.Body.Sleep)
				return err
			})
			if err != nil {
				return nil, err
			}
			s.count(ctx, "snapshots.restored", 1)
			return &deviceOutput{d}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteSnapshot", Method: http.MethodDelete, Path: "/api/v1/devices/{id}/snapshots/{snapshot}", Tags: tags,
		Security: signedIn, DefaultStatus: http.StatusNoContent, Summary: "Delete a snapshot; needs a recent sign-in",
	},
		func(ctx context.Context, in *snapshotPath) (*struct{}, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			if err := s.opts.Devices.DeleteSnapshot(ctx, in.ID, in.Snapshot); err != nil {
				return nil, deviceError(err)
			}
			return nil, nil
		})
}

// whileAsleep runs a snapshot operation and counts the online minutes of a
// device it put to sleep.
func (s *Server) whileAsleep(ctx context.Context, id string, op func() error) error {
	before, err := s.opts.Devices.Get(ctx, id)
	if err != nil {
		return deviceError(err)
	}
	err = op()
	if before.StartedAt != nil {
		s.countOnline(ctx, before)
		s.RecordGauges(ctx)
	}
	return deviceError(err)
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
	case errors.Is(err, devices.ErrNoRoom), errors.Is(err, devices.ErrNotRunning), errors.Is(err, devices.ErrBusy):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, devices.ErrUnsupported):
		return huma.Error501NotImplemented(err.Error())
	case errors.Is(err, devices.ErrNoSpace):
		return huma.NewError(http.StatusInsufficientStorage, noSpaceMessage)
	case errors.Is(err, devices.ErrTooLarge):
		return huma.Error413RequestEntityTooLarge(err.Error())
	}
	return apiError(err)
}

const noSpaceMessage = "The server is running out of disk space for snapshots. Delete old snapshots or free space on the host, then try again."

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
