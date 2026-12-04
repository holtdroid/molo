package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
)

type ApprovalDecision struct {
	Approve bool `json:"approve" doc:"true lets the agent's next step run, false refuses it"`
}

func (s *Server) registerSafety(api huma.API) {
	tags := []string{"mcp"}
	huma.Register(api, huma.Operation{
		OperationID: "listApprovals", Method: http.MethodGet, Path: "/api/v1/approvals", Tags: tags, Security: signedIn,
		Summary: "Open confirmations agents and scripts asked for", Description: "Kept in memory: a restart drops them and agents ask again.",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []approvals.Approval }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			out := []approvals.Approval{}
			if s.opts.Approvals != nil {
				out = s.opts.Approvals.Pending()
			}
			return &struct{ Body []approvals.Approval }{out}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "decideApproval", Method: http.MethodPost, Path: "/api/v1/approvals/{id}", Tags: tags, Security: signedIn,
		Summary: "Approve or deny an agent's step",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body ApprovalDecision
		},
		) (*struct{ Body approvals.Approval }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			if s.opts.Approvals == nil {
				return nil, huma.Error404NotFound(approvals.ErrNotFound.Error())
			}
			a, err := s.opts.Approvals.Decide(in.ID, in.Body.Approve)
			switch {
			case errors.Is(err, approvals.ErrNotFound):
				return nil, huma.Error404NotFound(err.Error())
			case errors.Is(err, approvals.ErrDecided):
				return nil, huma.Error409Conflict(err.Error())
			case err != nil:
				return nil, err
			}
			s.opts.Logger.Info("approval.resolve", "approval", a.ID, "device", a.Device, "status", a.Status)
			return &struct{ Body approvals.Approval }{a}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "getAppBlocks", Method: http.MethodGet, Path: "/api/v1/devices/{id}/app-blocks", Tags: tags, Security: signedIn,
		Summary: "Apps on the device that agents and scripts may not use",
	},
		func(ctx context.Context, in *deviceID) (*struct{ Body appblock.Blocklist }, error) {
			if err := s.ownDevice(ctx, in.ID); err != nil {
				return nil, err
			}
			l, err := s.opts.AppBlocks.Get(ctx, in.ID)
			return &struct{ Body appblock.Blocklist }{l}, err
		})

	huma.Register(api, huma.Operation{
		OperationID: "setAppBlocks", Method: http.MethodPut, Path: "/api/v1/devices/{id}/app-blocks", Tags: tags, Security: signedIn,
		Summary: "Replace the device's block list for agents",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body appblock.Blocklist
		},
		) (*struct{ Body appblock.Blocklist }, error) {
			if err := s.ownDevice(ctx, in.ID); err != nil {
				return nil, err
			}
			l, err := s.opts.AppBlocks.Put(ctx, in.ID, in.Body)
			if errors.Is(err, appblock.ErrInvalid) {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			if err != nil {
				return nil, err
			}
			s.opts.Logger.Info("app blocks changed", "device", in.ID, "categories", len(l.Categories), "blocked", len(l.Blocked), "allowed", len(l.Allowed))
			return &struct{ Body appblock.Blocklist }{l}, nil
		})
}
