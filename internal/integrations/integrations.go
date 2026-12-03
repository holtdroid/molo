// Package integrations is the switch for the maintainer's services: Molo
// Hub, molo-relay and the update check.
package integrations

import (
	"context"
	"errors"

	"github.com/holtdroid/molo/internal/db"
)

const keyAchievements = "integrations.achievements"

var ErrLocked = errors.New("integrations: turned off by MOLO_INTEGRATIONS")

type Service struct {
	db  *db.DB
	off bool
}

func New(d *db.DB, off bool) *Service { return &Service{db: d, off: off} }

type State struct {
	Enabled      bool `json:"enabled" doc:"false when MOLO_INTEGRATIONS=off: no request goes to Molo Hub, molo-relay or the update check"`
	Locked       bool `json:"locked" doc:"set by environment; the panel can't change it"`
	Achievements bool `json:"achievements" doc:"daily counters to Molo Hub and the Achievements page"`
	Relay        bool `json:"relay" doc:"push to the native apps through molo-relay"`
	UpdateCheck  bool `json:"updateCheck"`
}

func (s *Service) Off() bool { return s.off }

func (s *Service) State(ctx context.Context) (State, error) {
	if s.off {
		return State{Locked: true}, nil
	}
	achievements := true
	v, err := s.db.GetSetting(ctx, keyAchievements)
	switch {
	case err == nil:
		achievements = v == "on"
	case !db.IsNotFound(err):
		return State{}, err
	}
	return State{Enabled: true, Achievements: achievements, Relay: true, UpdateCheck: true}, nil
}

func (s *Service) SetAchievements(ctx context.Context, on bool) (State, error) {
	if s.off {
		return State{}, ErrLocked
	}
	v := "off"
	if on {
		v = "on"
	}
	if err := s.db.PutSetting(ctx, db.PutSettingParams{Key: keyAchievements, Value: v}); err != nil {
		return State{}, err
	}
	return s.State(ctx)
}
