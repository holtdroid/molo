package server

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/reminders"
)

const (
	SupportSiteURL     = "https://molo.example.dev/support"
	SupportSponsorsURL = "https://github.com/sponsors/molo-example"

	SupportFull     = "full"
	SupportAbstract = "abstract"
)

type SupportStatus struct {
	OneTimeAt    string  `json:"oneTimeAt,omitempty" format:"date"`
	Subscription *string `json:"subscription" enum:"active,inactive"`
	Months       int     `json:"months"`
}

type SupportView struct {
	Mode        string         `json:"mode" enum:"full,abstract" doc:"abstract: no prices, no Molo ID and no request to Molo Hub"`
	Reason      string         `json:"reason,omitempty" enum:"integrations-off,achievements-paused,no-identity,hub-unreachable"`
	ID          string         `json:"id,omitempty"`
	SiteURL     string         `json:"siteUrl"`
	Link        string         `json:"link" doc:"the support page; carries the public Molo ID in the URL fragment only"`
	SponsorsURL string         `json:"sponsorsUrl"`
	Tips        []int          `json:"tips" nullable:"false"`
	Monthly     []int          `json:"monthly" nullable:"false"`
	Status      *SupportStatus `json:"status,omitempty"`
}

// SupportLink puts the public Molo ID into the fragment, which never reaches
// the site's logs or Referer.
func SupportLink(site, id string) string {
	u, err := url.Parse(site)
	if err != nil || id == "" {
		return site
	}
	u.Fragment = url.Values{"id": {id}}.Encode()
	return u.String()
}

func supportStatus(s hubapi.Support) *SupportStatus {
	out := &SupportStatus{OneTimeAt: s.OneTimeAt, Months: s.Months}
	if s.Subscription != "" {
		sub := s.Subscription
		out.Subscription = &sub
	}
	return out
}

func reminderSupport(s hubapi.Support) reminders.Support {
	var out reminders.Support
	if t, err := time.Parse(time.DateOnly, s.OneTimeAt); err == nil {
		ms := t.UnixMilli()
		out.OneTimeAt = &ms
	}
	if s.Subscription != "" {
		sub := s.Subscription
		out.Subscription = &sub
	}
	return out
}

func (s *Server) support(ctx context.Context) (SupportView, error) {
	abstract := func(reason string) SupportView {
		return SupportView{
			Mode: SupportAbstract, Reason: reason, SiteURL: SupportSiteURL, Link: SupportSiteURL,
			SponsorsURL: SupportSponsorsURL, Tips: []int{}, Monthly: []int{},
		}
	}
	state, err := s.achievementsState(ctx)
	if err != nil {
		return SupportView{}, err
	}
	switch state {
	case AchievementsOff:
		return abstract("integrations-off"), nil
	case AchievementsPaused:
		return abstract("achievements-paused"), nil
	case AchievementsNeedsPersistence:
		return abstract("no-identity"), nil
	}
	info, err := s.opts.Hub.Support(ctx)
	if err != nil {
		s.opts.Logger.Warn("molo hub support info", "err", err)
		return abstract("hub-unreachable"), nil
	}
	id := s.opts.Identity.Current().ID()
	v := SupportView{
		Mode: SupportFull, ID: id, SiteURL: info.SiteURL, Link: SupportLink(info.SiteURL, id),
		SponsorsURL: info.SponsorsURL, Tips: info.Tips, Monthly: info.Monthly, Status: &SupportStatus{},
	}
	if v.SponsorsURL == "" {
		v.SponsorsURL = SupportSponsorsURL
	}
	if v.Tips == nil {
		v.Tips = []int{}
	}
	if v.Monthly == nil {
		v.Monthly = []int{}
	}
	cache, err := s.opts.Hub.Cached(ctx)
	if err != nil {
		return SupportView{}, err
	}
	if cache.State != nil {
		v.Status = supportStatus(cache.State.Support)
	}
	return v, nil
}

func (s *Server) registerSupport(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getSupport", Method: http.MethodGet, Path: "/api/v1/support", Tags: []string{"support"}, Security: signedIn,
		Summary: "Support page: prices and status from Molo Hub, or the abstract page when achievements are off",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body SupportView }, error) {
		if _, err := s.session(ctx); err != nil {
			return nil, err
		}
		v, err := s.support(ctx)
		if err != nil {
			return nil, err
		}
		return &struct{ Body SupportView }{v}, nil
	})
}
