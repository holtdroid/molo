package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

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
			return &deviceOutput{d}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "getDevice", Method: http.MethodGet, Path: "/api/v1/devices/{id}", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) { return s.opts.Devices.Get(ctx, in.ID) })
		})

	huma.Register(api, huma.Operation{OperationID: "wakeDevice", Method: http.MethodPost, Path: "/api/v1/devices/{id}/wake", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) { return s.opts.Devices.Start(ctx, in.ID) })
		})

	huma.Register(api, huma.Operation{OperationID: "sleepDevice", Method: http.MethodPost, Path: "/api/v1/devices/{id}/sleep", Tags: tags, Security: signedIn},
		func(ctx context.Context, in *deviceID) (*deviceOutput, error) {
			return s.device(ctx, func() (devices.Device, error) { return s.opts.Devices.Stop(ctx, in.ID) })
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteDevice", Method: http.MethodDelete, Path: "/api/v1/devices/{id}", Tags: tags, Security: signedIn,
		Summary: "Delete a device together with its data", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *deviceID) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			return nil, deviceError(s.opts.Devices.Delete(ctx, in.ID))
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
	if errors.Is(err, devices.ErrNoRoom) {
		return huma.Error409Conflict(err.Error())
	}
	return apiError(err)
}
