package agent

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

const (
	settingsKey  = "agent"
	approvedKey  = "agent-approved"
	ScriptsAPI   = "provider"
	ScriptsAgent = "agent"
	maxEgress    = 64
	maxApproved  = 500
)

var (
	ErrInvalid  = errors.New("agent: invalid settings")
	hostPattern = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	// Allowed are what the owner may give the built-in agent; never ai, and
	// never agent: it is the model and must not start more of itself.
	Allowed = []tokens.Capability{
		tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapNotify, tokens.CapWeb, tokens.CapTraffic,
		tokens.CapWallet, tokens.CapStudioWrite, tokens.CapSkillsRun, tokens.CapWebEval,
	}
	// DefaultCapabilities is the built-in agent preset.
	DefaultCapabilities = []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapNotify}
	// scriptDenied never reach a task a script started: no loops through
	// scripts, schedules or saved code.
	scriptDenied = []tokens.Capability{tokens.CapSkillsRun, tokens.CapStudioWrite, tokens.CapAI, tokens.CapAgent}
)

// Egress is what each backend reaches: its own hosts while it runs, and the
// installer's hosts only while an install runs. An entry matches the host
// and every subdomain.
var Egress = map[string]struct{ Hosts, Install []string }{
	agentd.BackendClaude: {
		Hosts:   []string{"anthropic.com", "claude.ai", "claude.com"},
		Install: []string{"claude.ai", "storage.googleapis.com", "downloads.claude.ai"},
	},
	agentd.BackendCodex: {
		Hosts:   []string{"openai.com", "chatgpt.com"},
		Install: []string{"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"},
	},
	agentd.BackendAgy: {
		Hosts:   []string{"googleapis.com", "accounts.google.com", "antigravity.google"},
		Install: []string{"antigravity.google", "antigravity-cli-auto-updater-974169037036.us-central1.run.app", "storage.googleapis.com", "dl.google.com"},
	},
	agentd.BackendFake: {},
}

type AgentLimits struct {
	Tasks   int     `json:"tasks" minimum:"0" doc:"agent tasks a month; 0 is no limit"`
	Minutes int     `json:"minutes" minimum:"0" doc:"minutes of agent work a month; 0 is no limit"`
	USD     float64 `json:"usd" minimum:"0" doc:"US dollars a month as the CLI reports them (API billing, or an estimate on a subscription); 0 is no limit"`
}

type AgentBudget struct {
	Server AgentLimits `json:"server" doc:"the whole server, the owner's own questions included"`
	Script AgentLimits `json:"script" doc:"each script"`
}

type AgentSettings struct {
	Enabled      bool                `json:"enabled" doc:"the molo-agent container runs"`
	Backend      string              `json:"backend" enum:"claude,codex,agy,fake" doc:"the CLI tasks run on"`
	ScriptsAI    string              `json:"scriptsAi" enum:"provider,agent" doc:"where scripts' ai.* calls go: the API providers of Settings → AI, or the built-in agent"`
	Capabilities []tokens.Capability `json:"capabilities" doc:"the most a task's token may hold; a script's task gets at most its run's needs on top"`
	Devices      []string            `json:"devices" doc:"devices the agent may use; empty is every device"`
	Egress       []string            `json:"egress" doc:"hosts the agent may reach besides its backend's; *.example.dev or example.dev, which covers subdomains"`
	MaxTurns     int                 `json:"maxTurns" minimum:"1" maximum:"200"`
	TimeoutSec   int                 `json:"timeoutSec" minimum:"10" maximum:"1800" doc:"the longest a task runs"`
	APIKeySecret string              `json:"apiKeySecret,omitempty" doc:"a server secret with the backend vendor's API key: tasks use API billing instead of the CLI's sign-in"`
	Budget       AgentBudget         `json:"budget"`
}

// Defaults: off, Claude Code, ai.* on the API providers, 30 turns and 5
// minutes a task, 300 tasks and 600 minutes a month for the server, 100 tasks
// and 120 minutes for each script.
func Defaults() AgentSettings {
	return AgentSettings{
		Backend: agentd.BackendClaude, ScriptsAI: ScriptsAPI, Capabilities: slices.Clone(DefaultCapabilities), Devices: []string{}, Egress: []string{},
		MaxTurns: 30, TimeoutSec: 300,
		Budget: AgentBudget{Server: AgentLimits{Tasks: 300, Minutes: 600}, Script: AgentLimits{Tasks: 100, Minutes: 120}},
	}
}

// Normalize checks settings and fills the defaults; fake is a backend only
// when fake is true.
func Normalize(s AgentSettings, fake bool) (AgentSettings, error) {
	d := Defaults()
	s.Backend = cmp.Or(s.Backend, d.Backend)
	if !slices.Contains(agentd.Backends, s.Backend) && (s.Backend != agentd.BackendFake || !fake) {
		return s, fmt.Errorf("%w: unknown backend %q", ErrInvalid, s.Backend)
	}
	s.ScriptsAI = cmp.Or(s.ScriptsAI, d.ScriptsAI)
	if s.ScriptsAI != ScriptsAPI && s.ScriptsAI != ScriptsAgent {
		return s, fmt.Errorf("%w: scriptsAi is provider or agent", ErrInvalid)
	}
	if s.Capabilities == nil {
		s.Capabilities = d.Capabilities
	}
	caps := []tokens.Capability{}
	for _, c := range s.Capabilities {
		if !slices.Contains(Allowed, c) {
			return s, fmt.Errorf("%w: the built-in agent can't hold %q", ErrInvalid, c)
		}
		if !slices.Contains(caps, c) {
			caps = append(caps, c)
		}
	}
	if len(caps) == 0 {
		return s, fmt.Errorf("%w: the agent needs at least one capability", ErrInvalid)
	}
	s.Capabilities = caps
	if s.Devices == nil {
		s.Devices = []string{}
	}
	if err := tokens.CheckDevices(s.Devices); err != nil {
		return s, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	hosts := []string{}
	for _, h := range s.Egress {
		h = strings.ToLower(strings.TrimSpace(h))
		if !hostPattern.MatchString(h) || net.ParseIP(h) != nil {
			return s, fmt.Errorf("%w: egress host %q is not a domain name", ErrInvalid, h)
		}
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) > maxEgress {
		return s, fmt.Errorf("%w: at most %d egress hosts", ErrInvalid, maxEgress)
	}
	slices.Sort(hosts)
	s.Egress = hosts
	s.MaxTurns = cmp.Or(s.MaxTurns, d.MaxTurns)
	s.TimeoutSec = cmp.Or(s.TimeoutSec, d.TimeoutSec)
	if s.MaxTurns < 1 || s.MaxTurns > 200 || s.TimeoutSec < 10 || s.TimeoutSec > 1800 {
		return s, fmt.Errorf("%w: maxTurns is 1 to 200 and timeoutSec 10 to 1800", ErrInvalid)
	}
	s.APIKeySecret = strings.TrimSpace(s.APIKeySecret)
	for _, l := range []AgentLimits{s.Budget.Server, s.Budget.Script} {
		if l.Tasks < 0 || l.Minutes < 0 || l.USD < 0 {
			return s, fmt.Errorf("%w: budgets are not negative", ErrInvalid)
		}
	}
	return s, nil
}

// SendsElsewhere says whether next lets the agent reach hosts prev did not.
func SendsElsewhere(prev, next AgentSettings) bool {
	for _, h := range next.Egress {
		if !slices.Contains(prev.Egress, h) {
			return true
		}
	}
	return false
}

func (s *Service) Settings(ctx context.Context) (AgentSettings, error) {
	raw, err := s.opts.DB.GetSetting(ctx, settingsKey)
	if errors.Is(err, sql.ErrNoRows) {
		return Defaults(), nil
	}
	if err != nil {
		return AgentSettings{}, err
	}
	return parseSettings(raw, s.opts.Fake), nil
}

func parseSettings(raw string, fake bool) AgentSettings {
	st := Defaults()
	if json.Unmarshal([]byte(raw), &st) != nil {
		return Defaults()
	}
	n, err := Normalize(st, fake)
	if err != nil {
		return Defaults()
	}
	return n
}

func (s *Service) saveSettings(ctx context.Context, st AgentSettings) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: settingsKey, Value: string(data)})
}

// Approved says whether the owner let a script revision give the agent input.
func (s *Service) Approved(ctx context.Context, slug, rev string) bool {
	list, _ := s.approved(ctx)
	return slices.Contains(list, slug+"@"+rev)
}

// Approve remembers that the owner let this script revision give the agent
// input on devices.
func (s *Service) Approve(ctx context.Context, slug, rev string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.approved(ctx)
	if err != nil {
		return err
	}
	key := slug + "@" + rev
	if slices.Contains(list, key) {
		return nil
	}
	list = append(list, key)
	if len(list) > maxApproved {
		list = list[len(list)-maxApproved:]
	}
	data, _ := json.Marshal(list)
	return s.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: approvedKey, Value: string(data)})
}

func (s *Service) approved(ctx context.Context) ([]string, error) {
	raw, err := s.opts.DB.GetSetting(ctx, approvedKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []string
	_ = json.Unmarshal([]byte(raw), &list)
	return list, nil
}

// Allowlist is every host the agent may reach now: the backend's, the
// installer's for backends in installing, the hosts of backends in
// signingIn, and the owner's.
func Allowlist(st AgentSettings, installing, signingIn []string) []string {
	out := append([]string{}, Egress[st.Backend].Hosts...)
	for _, b := range installing {
		out = append(out, Egress[b].Install...)
		out = append(out, Egress[b].Hosts...)
	}
	for _, b := range signingIn {
		out = append(out, Egress[b].Hosts...)
	}
	out = append(out, st.Egress...)
	slices.Sort(out)
	return slices.Compact(out)
}

// Matches says whether host is one of the entries or below one.
func Matches(list []string, host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, e := range list {
		e = strings.TrimPrefix(e, "*.")
		if host == e || strings.HasSuffix(host, "."+e) {
			return true
		}
	}
	return false
}
