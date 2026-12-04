package server

import (
	"context"
	"errors"
	"maps"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/home"
)

type LauncherView struct {
	State  home.LauncherState   `json:"state"`
	Groups []home.LauncherGroup `json:"groups"`
	Layout home.LauncherLayout  `json:"layout"`
}

type homeStateOutput struct{ Body home.LauncherState }

type homeViewOutput struct{ Body LauncherView }

type homeLayoutInput struct {
	ID   string `path:"id"`
	Body home.LauncherLayout
}

type homeLayoutOutput struct{ Body home.LauncherLayout }

type homeTaskInput struct {
	ID   string `path:"id"`
	Task int    `path:"task" minimum:"1"`
}

func (s *Server) registerHome(api huma.API) {
	tags := []string{"home"}

	huma.Register(api, huma.Operation{
		OperationID: "getHomeState", Method: http.MethodGet, Path: "/api/v1/devices/{id}/home/state", Tags: tags, Security: signedIn,
		Summary:     "What is in front and which app tasks run",
		Description: "Never wakes the device: 409 while it sleeps. `home` is true while Molo Home (or the stock launcher) is in front; the panel then draws its home screen over the stream.",
	},
		func(ctx context.Context, in *deviceID) (*homeStateOutput, error) {
			var st home.LauncherState
			err := s.withRunningAgent(ctx, in.ID, func(a *contract.AgentClient) (err error) {
				st, err = home.ReadState(ctx, a)
				return err
			})
			if err != nil {
				return nil, err
			}
			labelTasks(st.Tasks, s.appLabels(ctx))
			return &homeStateOutput{st}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "getHome", Method: http.MethodGet, Path: "/api/v1/devices/{id}/home", Tags: tags, Security: signedIn,
		Summary:     "The device's home screen: every launchable app in the owner's sections, and the running tasks",
		Description: "Never wakes the device. Groups: New (apps installed since the owner last looked, when layout.newApps is `new`), the owner's sections in order, then everything else A–Z. Labels come from the icon cache and fall back to the package name.",
	},
		func(ctx context.Context, in *deviceID) (*homeViewOutput, error) {
			var st home.LauncherState
			var launchable []string
			deviceLabels := map[string]string{}
			err := s.withRunningAgent(ctx, in.ID, func(a *contract.AgentClient) (err error) {
				if st, err = home.ReadState(ctx, a); err != nil {
					return err
				}
				if list, err := home.DeviceApps(ctx, a); err == nil {
					for _, app := range list {
						launchable = append(launchable, app.Package)
						deviceLabels[app.Package] = app.Label
					}
					return nil
				}
				launchable, err = home.Launchables(ctx, a)
				return err
			})
			if err != nil {
				return nil, err
			}
			store := s.opts.Home
			l, _, err := store.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			if !l.Seeded() {
				if err := store.Seed(ctx, in.ID, launchable...); err != nil {
					return nil, err
				}
				if l, _, err = store.Get(ctx, in.ID); err != nil {
					return nil, err
				}
			}
			labels := s.appLabels(ctx)
			if labels == nil {
				labels = map[string]string{}
			}
			maps.Copy(labels, deviceLabels)
			labelTasks(st.Tasks, labels)
			return &homeViewOutput{LauncherView{State: st, Groups: home.Groups(l, launchable, labels), Layout: l}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "putHomeLayout", Method: http.MethodPut, Path: "/api/v1/devices/{id}/home/layout", Tags: tags, Security: signedIn,
		Summary:     "Arrange the device's home screen",
		Description: "Named sections of packages in order, each package in one section. `version` is the one read; a stale one is 409. Apps in no section stay on the home screen, in New or A–Z.",
	},
		func(ctx context.Context, in *homeLayoutInput) (*homeLayoutOutput, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			if _, err := s.opts.Devices.Get(ctx, in.ID); err != nil {
				return nil, deviceError(err)
			}
			in.Body.Known = nil
			v, err := s.opts.Home.Put(ctx, in.ID, in.Body)
			if err != nil {
				return nil, homeError(err)
			}
			l, _, err := s.opts.Home.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			l.Version = v
			return &homeLayoutOutput{l}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "openHomeApp", Method: http.MethodPost, Path: "/api/v1/devices/{id}/home/apps/{package}/open", Tags: tags, Security: signedIn,
		Summary:       "Open an app from the home screen",
		Description:   "Starts the app, or brings its task to the front, and takes it out of New.",
		DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *appInput) (*struct{}, error) {
			if err := apps.Valid(in.Package); err != nil {
				return nil, appError(err)
			}
			err := s.withAgent(ctx, in.ID, func(_ string, a *contract.AgentClient) error { return apps.Launch(ctx, a, in.Package) })
			if err != nil {
				return nil, err
			}
			if err := s.opts.Home.Know(ctx, in.ID, in.Package); err != nil {
				s.opts.Logger.Warn("home: marking an app seen", "device", in.ID, "err", err)
			}
			return nil, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "closeHomeTask", Method: http.MethodPost, Path: "/api/v1/devices/{id}/home/tasks/{task}/close", Tags: tags, Security: signedIn,
		Summary:       "Close a running task",
		Description:   "Removes the task like swiping it away in recents; the app's process ends when nothing else of it runs.",
		DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *homeTaskInput) (*struct{}, error) {
			return nil, s.withRunningAgent(ctx, in.ID, func(a *contract.AgentClient) error { return home.CloseTask(ctx, a, in.Task) })
		})
}

// withRunningAgent runs fn against the agent of a device that already runs.
func (s *Server) withRunningAgent(ctx context.Context, id string, fn func(a *contract.AgentClient) error) error {
	if _, err := s.session(ctx); err != nil {
		return err
	}
	url, err := s.opts.Devices.AgentURL(ctx, id)
	if err != nil {
		return s.appError(id, err)
	}
	if err := fn(contract.NewAgentClient(url, nil)); err != nil {
		return s.appError(id, err)
	}
	return nil
}

func (s *Server) appLabels(ctx context.Context) map[string]string {
	if s.opts.Widgets == nil {
		return nil
	}
	src, ok := s.opts.Widgets.AppIcons.(interface {
		Labels(ctx context.Context) (map[string]string, error)
	})
	if !ok {
		return nil
	}
	labels, err := src.Labels(ctx)
	if err != nil {
		s.opts.Logger.Warn("home: app labels", "err", err)
	}
	return labels
}

func labelTasks(tasks []home.LauncherTask, labels map[string]string) {
	for i := range tasks {
		tasks[i].Label = labels[tasks[i].Package]
		if tasks[i].Label == "" {
			tasks[i].Label = home.Fallback(tasks[i].Package)
		}
	}
}

func homeError(err error) error {
	switch {
	case errors.Is(err, home.ErrStale):
		return huma.Error409Conflict("the home screen changed meanwhile; reload it and try again")
	case errors.Is(err, home.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}
