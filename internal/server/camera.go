package server

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"
)

type CameraSourceInput struct {
	Source contract.CameraSource `json:"source" enum:"bars,black" doc:"bars: the test card; black: no picture"`
}

func cameraError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, contract.ErrTooLarge):
		return huma.Error413RequestEntityTooLarge("the camera takes files up to 64 MiB")
	case errors.Is(err, contract.ErrUnsupported):
		return huma.Error422UnprocessableEntity("this device has no camera")
	case errors.Is(err, contract.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}

func (s *Server) registerCamera(api huma.API, mux *http.ServeMux) {
	tags := []string{"camera"}
	huma.Register(api, huma.Operation{
		OperationID: "getCamera", Method: http.MethodGet, Path: "/api/v1/devices/{id}/camera", Tags: tags, Security: signedIn,
		Summary: "What the device's camera shows; wakes a sleeping device",
	}, func(ctx context.Context, in *deviceID) (*struct{ Body contract.Camera }, error) {
		var c contract.Camera
		err := s.withAgent(ctx, in.ID, func(_ string, a *contract.AgentClient) (err error) {
			c, err = a.Camera(ctx)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body contract.Camera }{c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setCamera", Method: http.MethodPut, Path: "/api/v1/devices/{id}/camera", Tags: tags, Security: signedIn,
		Summary: "Switch the camera to the test card or no picture",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body CameraSourceInput
	},
	) (*struct{ Body contract.Camera }, error) {
		var c contract.Camera
		err := s.withAgent(ctx, in.ID, func(_ string, a *contract.AgentClient) (err error) {
			c, err = a.SetCamera(ctx, contract.SetCamera{Source: in.Body.Source})
			return cameraError(err)
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body contract.Camera }{c}, nil
	})

	mux.HandleFunc("PUT /api/v1/devices/{id}/camera/file", s.uploadCamera)
	s.documentCameraUpload(api)
}

func (s *Server) uploadCamera(w http.ResponseWriter, r *http.Request) {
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
	if r.ContentLength > contract.CameraFileMaxSize {
		writeError(w, huma.Error413RequestEntityTooLarge("the camera takes files up to 64 MiB"))
		return
	}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") {
		writeError(w, huma.Error415UnsupportedMediaType("the camera takes an image/* or video/* file"))
		return
	}
	name := strings.ToValidUTF8(r.URL.Query().Get("file"), "")
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	body := http.MaxBytesReader(w, r.Body, contract.CameraFileMaxSize)
	var c contract.Camera
	err := s.withAgent(ctx, id, func(_ string, a *contract.AgentClient) (err error) {
		c, err = a.UploadCamera(ctx, contract.CameraUpload{File: name, ContentType: ct}, body)
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return huma.Error413RequestEntityTooLarge("the camera takes files up to 64 MiB")
		}
		return cameraError(err)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.opts.Logger.Info("camera file", "device", id, "type", ct)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(c)
}

func (s *Server) documentCameraUpload(api huma.API) {
	oapi := api.OpenAPI()
	reg := oapi.Components.Schemas
	errSchema := reg.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")
	errResp := func(desc string) *huma.Response {
		return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{"application/problem+json": {Schema: errSchema}}}
	}
	binary := &huma.Schema{Type: "string", Format: "binary"}
	oapi.AddOperation(&huma.Operation{
		OperationID: "uploadCamera", Method: http.MethodPut, Path: "/api/v1/devices/{id}/camera/file", Tags: []string{"camera"}, Security: signedIn,
		Summary:     "Show an image or a video on the device's camera",
		Description: "The file as the request body, up to 64 MiB, streamed to the device's agent; the camera shows it on repeat until another source is picked. Wakes a sleeping device.",
		Parameters: []*huma.Param{
			{Name: "id", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}},
			{Name: "file", In: "query", Schema: &huma.Schema{Type: "string", MaxLength: new(200)}, Description: "the file's name, shown as the camera's file"},
		},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"image/*": {Schema: binary}, "video/*": {Schema: binary}}},
		Responses: map[string]*huma.Response{
			"200": {Description: "The camera", Content: map[string]*huma.MediaType{"application/json": {
				Schema: reg.Schema(reflect.TypeFor[contract.Camera](), true, ""),
			}}},
			"404": errResp("No such device"),
			"409": errResp("The device is still starting"),
			"413": errResp("The file is over 64 MiB"),
			"415": errResp("Not an image or a video"),
			"422": errResp("The agent refused the file, or the device has no camera"),
		},
	})
}
