package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/devices"
)

const apkType = "application/vnd.android.package-archive"

type InstalledApp struct {
	Package     string `json:"package"`
	Label       string `json:"label,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	VersionCode int32  `json:"versionCode,omitempty"`
	Icon        []byte `json:"icon,omitempty" doc:"launcher icon, PNG"`
}

type appInput struct {
	ID      string `path:"id"`
	Package string `path:"package" doc:"package name, like com.example.app"`
}

type appsOutput struct{ Body []apps.App }

func (s *Server) registerApps(api huma.API, mux *http.ServeMux) {
	tags := []string{"apps"}

	huma.Register(api, huma.Operation{
		OperationID: "listApps", Method: http.MethodGet, Path: "/api/v1/devices/{id}/apps", Tags: tags, Security: signedIn,
		Summary: "Apps the owner installed on the device; wakes a sleeping device",
	},
		func(ctx context.Context, in *deviceID) (*appsOutput, error) {
			var list []apps.App
			err := s.withAgent(ctx, in.ID, func(_ string, a *contract.AgentClient) (err error) {
				list, err = apps.List(ctx, a)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &appsOutput{list}, nil
		})

	action := func(id, path, summary string, method string, run func(context.Context, apps.Runner, string) error) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: method, Path: path, Tags: tags, Security: signedIn,
			Summary: summary, DefaultStatus: http.StatusNoContent,
		},
			func(ctx context.Context, in *appInput) (*struct{}, error) {
				if err := apps.Valid(in.Package); err != nil {
					return nil, appError(err)
				}
				return nil, s.withAgent(ctx, in.ID, func(_ string, a *contract.AgentClient) error { return run(ctx, a, in.Package) })
			})
	}
	action("launchApp", "/api/v1/devices/{id}/apps/{package}/launch", "Start the app", http.MethodPost, apps.Launch)
	action("stopApp", "/api/v1/devices/{id}/apps/{package}/stop", "Force-stop the app", http.MethodPost, apps.Stop)
	action("uninstallApp", "/api/v1/devices/{id}/apps/{package}", "Remove the app and its data", http.MethodDelete, apps.Uninstall)

	mux.HandleFunc("POST /api/v1/devices/{id}/apps", s.installApp)
	s.documentInstall(api)
}

// withAgent runs fn against the device's agent, waking the device first.
func (s *Server) withAgent(ctx context.Context, id string, fn func(agentURL string, a *contract.AgentClient) error) error {
	if _, err := s.session(ctx); err != nil {
		return err
	}
	raw, a, err := devices.Await(ctx, s.opts.Devices, id, devices.AwaitOptions{
		Deadline: time.Now().Add(45 * time.Second),
		OnWake:   func(ctx context.Context, before, after devices.Device) { s.countWake(ctx, before, after) },
	})
	if err != nil {
		return s.appError(id, err)
	}
	defer s.opts.Devices.Hold(id)()
	if err := fn(raw, a); err != nil {
		return s.appError(id, err)
	}
	return nil
}

func (s *Server) appError(id string, err error) error {
	var f *apps.Failure
	var se huma.StatusError
	switch {
	case errors.As(err, &se):
		return err
	case errors.Is(err, devices.ErrStarting):
		return huma.Error409Conflict("the device is still starting; try again in a few seconds")
	case errors.As(err, &f):
		return huma.Error422UnprocessableEntity(f.Msg)
	case errors.Is(err, devices.ErrNotFound), errors.Is(err, devices.ErrNoRoom), errors.Is(err, devices.ErrNotRunning),
		errors.Is(err, devices.ErrUnsupported), errors.Is(err, apps.ErrInvalid), errors.Is(err, devices.ErrBusy):
		return appError(err)
	}
	s.opts.Logger.Warn("device agent", "device", id, "err", err)
	return huma.Error502BadGateway("the device's agent didn't answer")
}

func appError(err error) error {
	switch {
	case errors.Is(err, apps.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, apps.ErrTooLarge):
		return huma.Error413RequestEntityTooLarge(err.Error())
	}
	return deviceError(err)
}

func (s *Server) installApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := s.session(ctx); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.opts.Devices.Get(ctx, id); err != nil {
		writeError(w, deviceError(err))
		return
	}
	max := s.opts.Uploads.Max()
	if r.ContentLength > max+1<<20 {
		writeError(w, appError(apps.ErrTooLarge))
		return
	}
	if !s.claimInstall(id) {
		writeError(w, huma.Error409Conflict("another build is being installed on this device"))
		return
	}
	defer s.releaseInstall(id)
	body, err := uploadBody(r, http.MaxBytesReader(w, r.Body, max+1<<20))
	if err != nil {
		writeError(w, appError(err))
		return
	}
	up, err := s.opts.Uploads.Save(body)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		err = apps.ErrTooLarge
	}
	if err != nil {
		if !errors.Is(err, apps.ErrInvalid) && !errors.Is(err, apps.ErrTooLarge) {
			s.opts.Logger.Warn("app upload", "device", id, "err", err)
			err = huma.Error400BadRequest("the upload didn't finish")
		}
		writeError(w, appError(err))
		return
	}
	defer s.opts.Uploads.Remove(up)
	f, err := os.Open(up.Path)
	if err != nil {
		writeError(w, err)
		return
	}
	defer f.Close()
	err = s.withAgent(ctx, id, func(agentURL string, _ *contract.AgentClient) error {
		return apps.Install(ctx, agentURL, nil, f, up.Size)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.opts.Logger.Info("app installed", "device", id, "package", up.Meta.Package, "version", up.Meta.VersionName, "bytes", up.Size)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(InstalledApp{
		Package: up.Meta.Package, Label: up.Meta.Label, VersionName: up.Meta.VersionName, VersionCode: up.Meta.VersionCode, Icon: up.Icon,
	})
}

// uploadBody is the request body or, for a multipart form, its first file.
func uploadBody(r *http.Request, body io.ReadCloser) (io.Reader, error) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" {
		return body, nil
	}
	r.Body = body
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", apps.ErrInvalid, err)
	}
	for {
		part, err := mr.NextPart()
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, apps.ErrTooLarge
		}
		if err != nil {
			return nil, fmt.Errorf("%w: the form has no file", apps.ErrInvalid)
		}
		if part.FileName() != "" {
			return part, nil
		}
	}
}

func writeError(w http.ResponseWriter, err error) {
	var se huma.StatusError
	if !errors.As(apiError(err), &se) {
		se = huma.Error500InternalServerError("internal server error")
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(se.GetStatus())
	_ = json.NewEncoder(w).Encode(se)
}

func (s *Server) claimInstall(id string) bool {
	s.installsMu.Lock()
	defer s.installsMu.Unlock()
	if s.installs[id] {
		return false
	}
	s.installs[id] = true
	return true
}

func (s *Server) releaseInstall(id string) {
	s.installsMu.Lock()
	defer s.installsMu.Unlock()
	delete(s.installs, id)
}

func (s *Server) documentInstall(api huma.API) {
	oapi := api.OpenAPI()
	reg := oapi.Components.Schemas
	errSchema := reg.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")
	errResp := func(desc string) *huma.Response {
		return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{"application/problem+json": {Schema: errSchema}}}
	}
	binary := &huma.Schema{Type: "string", Format: "binary"}
	oapi.AddOperation(&huma.Operation{
		OperationID: "installApp", Method: http.MethodPost, Path: "/api/v1/devices/{id}/apps", Tags: []string{"apps"}, Security: signedIn,
		Summary:     "Install a build",
		Description: "The build as the request body, or the first file of a multipart form. Limited by apps.maxUploadMb; wakes a sleeping device and installs over an installed version, keeping its data.",
		Parameters:  []*huma.Param{{Name: "id", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}}},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			apkType:                    {Schema: binary},
			"application/octet-stream": {Schema: binary},
			"multipart/form-data":      {Schema: &huma.Schema{Type: "object", Properties: map[string]*huma.Schema{"file": binary}}},
		}},
		Responses: map[string]*huma.Response{
			"201": {Description: "Installed", Content: map[string]*huma.MediaType{"application/json": {
				Schema: reg.Schema(reflect.TypeFor[InstalledApp](), true, ""),
			}}},
			"404":     errResp("No such device"),
			"409":     errResp("Another install is running or the device is still starting"),
			"413":     errResp("The build is larger than apps.maxUploadMb"),
			"422":     errResp("Not a build, or the device refused it"),
			"default": errResp("Error"),
		},
	})
}
