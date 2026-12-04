package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/push"
	"github.com/holtdroid/molo/internal/runs"
)

type PushState struct {
	PublicKey     string         `json:"publicKey" doc:"VAPID application server key, base64url; the browser subscribes with it"`
	Persistent    bool           `json:"persistent" doc:"false with database.type memory: the key and subscriptions end with the server, and the panel subscribes again"`
	Subscriptions []push.Browser `json:"subscriptions"`
}

type PushKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

type PushSubscribeInput struct {
	Endpoint string   `json:"endpoint" maxLength:"2048"`
	Keys     PushKeys `json:"keys"`
	Label    string   `json:"label,omitempty" maxLength:"200"`
}

func (s *Server) pushService(ctx context.Context) (*push.Service, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	if s.opts.Push == nil {
		return nil, huma.Error503ServiceUnavailable("web push is not available")
	}
	return s.opts.Push, nil
}

func pushError(err error) error {
	switch {
	case errors.Is(err, push.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, push.ErrFull):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, push.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	}
	return err
}

func (s *Server) registerPush(api huma.API) {
	tags := []string{"push"}
	huma.Register(api, huma.Operation{
		OperationID: "getPush", Method: http.MethodGet, Path: "/api/v1/push", Tags: tags, Security: signedIn,
		Summary: "The VAPID key and the browsers that get push",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body PushState }, error) {
		p, err := s.pushService(ctx)
		if err != nil {
			return nil, err
		}
		list, err := p.List(ctx)
		if err != nil {
			return nil, err
		}
		return &struct{ Body PushState }{PushState{PublicKey: p.PublicKey(), Persistent: s.opts.Database == "sqlite", Subscriptions: list}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "subscribePush", Method: http.MethodPost, Path: "/api/v1/push/subscriptions", Tags: tags, Security: signedIn,
		Summary: "Add this browser's push subscription, or renew it", MaxBodyBytes: 8 << 10,
	}, func(ctx context.Context, in *struct{ Body PushSubscribeInput }) (*struct{ Body push.Browser }, error) {
		p, err := s.pushService(ctx)
		if err != nil {
			return nil, err
		}
		sub, err := p.Subscribe(ctx, push.SubscribeInput{Endpoint: in.Body.Endpoint, P256dh: in.Body.Keys.P256dh, Auth: in.Body.Keys.Auth, Label: in.Body.Label})
		if err != nil {
			return nil, pushError(err)
		}
		return &struct{ Body push.Browser }{sub}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unsubscribePush", Method: http.MethodDelete, Path: "/api/v1/push/subscriptions/{id}", Tags: tags, Security: signedIn,
		Summary: "Stop push to a browser", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	},
	) (*struct{}, error) {
		p, err := s.pushService(ctx)
		if err != nil {
			return nil, err
		}
		return nil, pushError(p.Unsubscribe(ctx, in.ID, ""))
	})

	huma.Register(api, huma.Operation{
		OperationID: "testPush", Method: http.MethodPost, Path: "/api/v1/push/test", Tags: tags, Security: signedIn,
		Summary: "Send a test notification to every subscribed browser",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body push.Delivery }, error) {
		p, err := s.pushService(ctx)
		if err != nil {
			return nil, err
		}
		res, err := p.Send(ctx, push.Message{Kind: push.KindTest, Title: "Molo push works", Body: "Notifications from this server reach this browser.", URL: "/settings", Tag: "test"})
		if err != nil {
			return nil, err
		}
		return &struct{ Body push.Delivery }{res}, nil
	})
}

func approvalPush(a approvals.Approval) (push.Message, bool) {
	if a.Status != approvals.Pending {
		return push.Message{}, false
	}
	return push.Message{
		Kind: push.KindApproval, Title: a.Agent + " needs your OK", Body: a.Text,
		URL: "/devices/" + url.PathEscape(a.Device), Tag: a.ID,
	}, true
}

func notificationPush(n notify.AgentNotification) push.Message {
	body := n.Body
	if body == "" {
		body = "From " + n.Sender
	}
	return push.Message{Kind: push.KindNotification, Title: n.Title, Body: body, URL: "/inbox", Tag: n.ID}
}

func promptPush(p runs.Prompt) push.Message {
	return push.Message{Kind: push.KindPrompt, Title: p.Name + " asks you", Body: p.Question, URL: "/devices", Tag: p.ID}
}
