package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/traffic"
)

type TrafficState traffic.State

type trafficOutput struct{ Body TrafficState }

type trafficFlows struct {
	Flows []contract.DevToolsRequest `json:"flows" nullable:"false" doc:"oldest first, without bodies"`
	Last  int64                      `json:"last" doc:"pass as since to get only newer flows"`
	More  bool                       `json:"more,omitempty"`
}

type trafficFlowsInput struct {
	ID          string `path:"id"`
	Since       int64  `query:"since" minimum:"0" doc:"only flows with a larger seq"`
	Host        string `query:"host"`
	Path        string `query:"path"`
	Contains    string `query:"contains"`
	Method      string `query:"method"`
	Status      string `query:"status" pattern:"^([1-5][0-9][0-9]|[1-5][xX][xX])?$"`
	ContentType string `query:"contentType"`
	Limit       int    `query:"limit" minimum:"0" maximum:"500" doc:"default 100"`
}

func (s *Server) registerTraffic(api huma.API) {
	tags := []string{"traffic"}

	huma.Register(api, huma.Operation{
		OperationID: "getTraffic", Method: http.MethodGet, Path: "/api/v1/devices/{id}/traffic", Tags: tags, Security: signedIn,
		Summary: "The device's traffic mode, open capture windows and what its agent's proxy says",
	}, func(ctx context.Context, in *deviceID) (*trafficOutput, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		return &trafficOutput{TrafficState(s.opts.Traffic.State(ctx, in.ID))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setTrafficMode", Method: http.MethodPut, Path: "/api/v1/devices/{id}/traffic", Tags: tags, Security: signedIn,
		Summary: "Choose whether the device's app traffic can be read: off, on-demand or always",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Mode traffic.Mode `json:"mode" enum:"off,on-demand,always"`
		}
	},
	) (*trafficOutput, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		st, err := s.opts.Traffic.SetMode(ctx, in.ID, in.Body.Mode)
		if err != nil {
			return nil, trafficError(err)
		}
		return &trafficOutput{TrafficState(st)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openTrafficCapture", Method: http.MethodPost, Path: "/api/v1/devices/{id}/traffic/capture", Tags: tags, Security: signedIn,
		Summary: "Open or extend the owner's capture window: HTTPS is decrypted while it is open in on-demand mode",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body *struct {
			Minutes int `json:"minutes,omitempty" minimum:"0" maximum:"30" doc:"default 10"`
		}
	},
	) (*trafficOutput, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		minutes := 0
		if in.Body != nil {
			minutes = in.Body.Minutes
		}
		if _, err := s.opts.Traffic.Open(ctx, in.ID, "owner", time.Duration(minutes)*time.Minute); err != nil {
			return nil, trafficError(err)
		}
		return &trafficOutput{TrafficState(s.opts.Traffic.State(ctx, in.ID))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "closeTrafficCapture", Method: http.MethodDelete, Path: "/api/v1/devices/{id}/traffic/capture", Tags: tags, Security: signedIn,
		Summary: "Close every capture window on the device, the agents' and scripts' too",
	}, func(ctx context.Context, in *deviceID) (*trafficOutput, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		for _, w := range s.opts.Traffic.State(ctx, in.ID).Windows {
			s.opts.Traffic.Close(ctx, in.ID, w.ID)
		}
		return &trafficOutput{TrafficState(s.opts.Traffic.State(ctx, in.ID))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listTrafficFlows", Method: http.MethodGet, Path: "/api/v1/devices/{id}/traffic/flows", Tags: tags, Security: signedIn,
		Summary: "Finished flows from the device's proxy, without bodies",
	}, func(ctx context.Context, in *trafficFlowsInput) (*struct{ Body trafficFlows }, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		limit := in.Limit
		if limit == 0 {
			limit = 100
		}
		f, err := s.opts.Traffic.Flows(ctx, in.ID, contract.MITMQuery{
			Since: in.Since, Host: in.Host, Path: in.Path, Contains: in.Contains, Method: in.Method, Status: in.Status, ContentType: in.ContentType, Limit: limit,
		})
		if err != nil {
			return nil, trafficError(err)
		}
		if f.Flows == nil {
			f.Flows = []contract.DevToolsRequest{}
		}
		return &struct{ Body trafficFlows }{trafficFlows{Flows: f.Flows, Last: f.Last, More: f.More}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getTrafficFlow", Method: http.MethodGet, Path: "/api/v1/devices/{id}/traffic/flows/{flow}", Tags: tags, Security: signedIn,
		Summary: "One finished flow with its headers and bodies",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Flow string `path:"flow"`
	},
	) (*struct{ Body contract.DevToolsRequest }, error) {
		if err := s.trafficDevice(ctx, in.ID); err != nil {
			return nil, err
		}
		f, err := s.opts.Traffic.Flow(ctx, in.ID, in.Flow)
		if err != nil {
			return nil, trafficError(err)
		}
		return &struct{ Body contract.DevToolsRequest }{f}, nil
	})
}

func (s *Server) trafficDevice(ctx context.Context, id string) error {
	if _, err := s.session(ctx); err != nil {
		return err
	}
	if s.opts.Traffic == nil {
		return huma.Error501NotImplemented("traffic is not available on this server")
	}
	if _, err := s.opts.Devices.Get(ctx, id); err != nil {
		return deviceError(err)
	}
	return nil
}

func trafficError(err error) error {
	switch {
	case errors.Is(err, traffic.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, traffic.ErrOff), errors.Is(err, traffic.ErrUnavailable):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, contract.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	}
	return deviceError(err)
}
