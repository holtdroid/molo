// Package ai runs the server's few model calls for scripts (summarize,
// translate, classify, extract) through the owner's providers: keys stay
// server secrets, monthly budgets are checked before every call and usage
// is kept in sqlite.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/vars"
)

const (
	KindOpenAI     = "openai"
	KindAnthropic  = "anthropic"
	settingsKey    = "ai"
	formerKey      = "ai-former-keys"
	MaxInput       = 48 << 10
	DefaultTimeout = 30 * time.Second
	maxProviders   = 16
	maxScripts     = 200
	minOutput      = 256
	retention      = 400 * 24 * time.Hour
	recentCalls    = 50
	maxErrorText   = 300
)

const (
	CodeUnconfigured = "ai_unconfigured"
	CodeBudget       = "ai_budget"
	CodeInvalid      = "ai_invalid"
	CodeTimeout      = "ai_timeout"
	CodeProvider     = "ai_provider"
	CodeOutput       = "ai_output"
)

var (
	ErrInvalid    = errors.New("ai: invalid settings")
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	scriptPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	defaultBase   = map[string]string{KindOpenAI: "https://api.openai.com/v1", KindAnthropic: "https://api.anthropic.com"}
)

// Error is what a failed call returns to scripts: Code is one of the
// Code* constants and leads the message.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func fail(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Code is the Code of an *Error, or empty.
func Code(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}

type Provider struct {
	Name        string  `json:"name" doc:"a–z, 0–9 and -; scripts pick a provider other than the default with {provider: name}"`
	Kind        string  `json:"kind" enum:"openai,anthropic" doc:"openai: any OpenAI-compatible chat/completions API (OpenAI, OpenRouter, Ollama, vLLM, LM Studio, Groq); anthropic: the Claude Messages API"`
	BaseURL     string  `json:"baseUrl,omitempty" doc:"empty: https://api.openai.com/v1 or https://api.anthropic.com"`
	Model       string  `json:"model" doc:"the model id the provider expects"`
	KeySecret   string  `json:"keySecret,omitempty" doc:"name of the server secret that holds the API key; empty for a local server without keys"`
	InputPrice  float64 `json:"inputPrice,omitempty" minimum:"0" doc:"US dollars per million input tokens; 0 leaves the provider out of money budgets"`
	OutputPrice float64 `json:"outputPrice,omitempty" minimum:"0" doc:"US dollars per million output tokens"`
}

func (p Provider) base() string {
	if p.BaseURL != "" {
		return strings.TrimRight(p.BaseURL, "/")
	}
	return defaultBase[p.Kind]
}

func (p Provider) cost(in, out int64) int64 {
	return int64(math.Round(float64(in)*p.InputPrice + float64(out)*p.OutputPrice))
}

type Limit struct {
	Tokens int64   `json:"tokens" minimum:"0" doc:"input plus output tokens a month; 0 is no limit"`
	USD    float64 `json:"usd" minimum:"0" doc:"US dollars a month at the providers' prices; 0 is no limit"`
}

func (l Limit) micros() int64 { return int64(math.Round(l.USD * 1e6)) }

type ScriptLimit struct {
	Script string  `json:"script" doc:"script slug"`
	Tokens int64   `json:"tokens" minimum:"0"`
	USD    float64 `json:"usd" minimum:"0"`
}

type Config struct {
	Providers []Provider    `json:"providers"`
	Default   string        `json:"default,omitempty" doc:"the provider ai.* use unless a call names another"`
	Server    Limit         `json:"server" doc:"monthly budget of the whole server, owner tests included"`
	Script    Limit         `json:"script" doc:"monthly budget of each script that scripts does not list"`
	Scripts   []ScriptLimit `json:"scripts" doc:"monthly budgets of single scripts"`
}

// Defaults is what a server starts with: no providers, 2 M tokens a month
// for the server and 200 k for each script.
func Defaults() Config {
	return Config{Providers: []Provider{}, Server: Limit{Tokens: 2_000_000}, Script: Limit{Tokens: 200_000}, Scripts: []ScriptLimit{}}
}

func (s Config) provider(name string) (Provider, bool) {
	for _, p := range s.Providers {
		if p.Name == name {
			return p, true
		}
	}
	return Provider{}, false
}

func (s Config) limit(script string) Limit {
	for _, l := range s.Scripts {
		if l.Script == script {
			return Limit{Tokens: l.Tokens, USD: l.USD}
		}
	}
	return s.Script
}

// DefaultKeySecret is the secret name a provider's key gets when the owner
// enters it without naming one.
func DefaultKeySecret(provider string) string {
	return "AI_" + strings.ToUpper(strings.ReplaceAll(provider, "-", "_")) + "_KEY"
}

// Normalize checks settings and fills the default provider; it returns
// ErrInvalid with what is wrong.
func Normalize(s Config) (Config, error) {
	bad := func(format string, args ...any) (Config, error) {
		return Config{}, fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
	}
	if len(s.Providers) > maxProviders {
		return bad("at most %d providers", maxProviders)
	}
	out := Config{Providers: []Provider{}, Default: strings.TrimSpace(s.Default), Server: s.Server, Script: s.Script, Scripts: []ScriptLimit{}}
	for _, p := range s.Providers {
		p.Name, p.Model, p.BaseURL, p.KeySecret = strings.TrimSpace(p.Name), strings.TrimSpace(p.Model), strings.TrimSpace(p.BaseURL), strings.TrimSpace(p.KeySecret)
		switch {
		case !namePattern.MatchString(p.Name):
			return bad("provider name %q: a–z, 0–9 and -, up to 32 characters", p.Name)
		case slices.ContainsFunc(out.Providers, func(q Provider) bool { return q.Name == p.Name }):
			return bad("two providers are named %s", p.Name)
		case p.Kind != KindOpenAI && p.Kind != KindAnthropic:
			return bad("provider %s: kind is openai or anthropic", p.Name)
		case p.Model == "" || utf8.RuneCountInString(p.Model) > 128 || strings.ContainsAny(p.Model, " \t\n"):
			return bad("provider %s: a model id, up to 128 characters without spaces", p.Name)
		case p.KeySecret != "" && !vars.ValidName(p.KeySecret):
			return bad("provider %s: the key secret is a variable name (A–Z, 0–9 and _)", p.Name)
		case p.InputPrice < 0 || p.OutputPrice < 0 || p.InputPrice > 1000 || p.OutputPrice > 1000:
			return bad("provider %s: prices are 0 to 1000 dollars per million tokens", p.Name)
		}
		if p.BaseURL != "" {
			u, err := url.Parse(p.BaseURL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return bad("provider %s: the base URL is http(s)://host/path without credentials or a query", p.Name)
			}
		}
		out.Providers = append(out.Providers, p)
	}
	switch {
	case out.Default == "" && len(out.Providers) > 0:
		out.Default = out.Providers[0].Name
	case out.Default != "":
		if _, ok := out.provider(out.Default); !ok {
			return bad("the default provider %s is not in the list", out.Default)
		}
	}
	for _, l := range []Limit{s.Server, s.Script} {
		if l.Tokens < 0 || l.USD < 0 || l.USD > 1e6 {
			return bad("a budget is 0 or more tokens and 0 to 1 000 000 dollars")
		}
	}
	if len(s.Scripts) > maxScripts {
		return bad("at most %d script budgets", maxScripts)
	}
	for _, l := range s.Scripts {
		l.Script = strings.TrimSpace(l.Script)
		switch {
		case !scriptPattern.MatchString(l.Script):
			return bad("script budget %q: a script slug", l.Script)
		case slices.ContainsFunc(out.Scripts, func(q ScriptLimit) bool { return q.Script == l.Script }):
			return bad("two budgets for %s", l.Script)
		case l.Tokens < 0 || l.USD < 0 || l.USD > 1e6:
			return bad("script budget %s: 0 or more tokens and 0 to 1 000 000 dollars", l.Script)
		}
		out.Scripts = append(out.Scripts, l)
	}
	return out, nil
}

// Secrets resolves provider keys; only server-scope secrets are keys.
type Secrets interface {
	Get(ctx context.Context, script, name string) (vars.Value, error)
}

type Options struct {
	DB      *db.DB
	Secrets Secrets
	Mask    func(string) string
	HTTP    *http.Client
	Timeout time.Duration
	Now     func() time.Time
	Logger  *slog.Logger
}

type Service struct {
	opts     Options
	write    sync.Mutex
	mu       sync.Mutex
	inflight map[*reservation]struct{}
}

type reservation struct {
	script string
	tokens int64
	micros int64
}

func New(opts Options) *Service {
	client := http.Client{}
	if opts.HTTP != nil {
		client = *opts.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	opts.HTTP = &client
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Mask == nil {
		opts.Mask = func(s string) string { return s }
	}
	return &Service{opts: opts, inflight: map[*reservation]struct{}{}}
}

func (s *Service) Settings(ctx context.Context) (Config, error) {
	raw, err := s.opts.DB.GetSetting(ctx, settingsKey)
	if db.IsNotFound(err) {
		return Defaults(), nil
	}
	if err != nil {
		return Config{}, err
	}
	out := Defaults()
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Config{}, fmt.Errorf("ai settings unreadable: %w", err)
	}
	if out.Providers == nil {
		out.Providers = []Provider{}
	}
	if out.Scripts == nil {
		out.Scripts = []ScriptLimit{}
	}
	return out, nil
}

func (s *Service) Save(ctx context.Context, in Config) (Config, error) {
	out, err := Normalize(in)
	if err != nil {
		return Config{}, err
	}
	data, err := json.Marshal(out)
	if err != nil {
		return Config{}, err
	}
	s.write.Lock()
	defer s.write.Unlock()
	prev, err := s.Settings(ctx)
	if err != nil {
		return Config{}, err
	}
	former, err := s.formerKeys(ctx)
	if err != nil {
		return Config{}, err
	}
	for _, p := range prev.Providers {
		if p.KeySecret != "" {
			former = append(former, p.KeySecret)
		}
	}
	keep := []string{}
	for _, name := range former {
		if slices.Contains(keep, name) || slices.ContainsFunc(out.Providers, func(p Provider) bool { return p.KeySecret == name }) {
			continue
		}
		if _, err := s.opts.Secrets.Get(ctx, "", name); err != nil {
			continue
		}
		keep = append(keep, name)
	}
	formerData, err := json.Marshal(keep)
	if err != nil {
		return Config{}, err
	}
	if err := s.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: formerKey, Value: string(formerData)}); err != nil {
		return Config{}, err
	}
	if err := s.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: settingsKey, Value: string(data)}); err != nil {
		return Config{}, err
	}
	return out, nil
}

func (s *Service) formerKeys(ctx context.Context) ([]string, error) {
	raw, err := s.opts.DB.GetSetting(ctx, formerKey)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("ai former keys unreadable: %w", err)
	}
	return out, nil
}

// IsKey says whether a secret holds a provider key, now or before a
// provider dropped it: scripts never get those.
func (s *Service) IsKey(ctx context.Context, name string) bool {
	st, err := s.Settings(ctx)
	if err != nil {
		return true
	}
	if slices.ContainsFunc(st.Providers, func(p Provider) bool { return p.KeySecret == name }) {
		return true
	}
	former, err := s.formerKeys(ctx)
	return err != nil || slices.Contains(former, name)
}

// SendsKeysElsewhere says whether next sends a key secret where prev did
// not: a secret no provider used, or one to another kind or base URL.
func SendsKeysElsewhere(prev, next Config) bool {
	for _, p := range next.Providers {
		if p.KeySecret == "" {
			continue
		}
		if !slices.ContainsFunc(prev.Providers, func(q Provider) bool {
			return q.KeySecret == p.KeySecret && q.Kind == p.Kind && q.base() == p.base()
		}) {
			return true
		}
	}
	return false
}

// MissingKeys lists the providers whose key secret is not set.
func (s *Service) MissingKeys(ctx context.Context, st Config) []string {
	out := []string{}
	for _, p := range st.Providers {
		if p.KeySecret == "" {
			continue
		}
		if v, err := s.opts.Secrets.Get(ctx, "", p.KeySecret); err != nil || v.Kind != vars.KindSecret {
			out = append(out, p.Name)
		}
	}
	return out
}

// Call is one model call: Input is the untrusted text, System the
// instructions, Schema a normalized JSON schema for structured output.
type Call struct {
	Script    string
	Run       string
	Op        string
	Provider  string
	System    string
	Input     string
	Schema    map[string]any
	MaxTokens int
}

type Result struct {
	Text         string          `json:"text,omitempty"`
	JSON         json.RawMessage `json:"json,omitempty"`
	Provider     string          `json:"provider"`
	Model        string          `json:"model"`
	InputTokens  int64           `json:"inputTokens"`
	OutputTokens int64           `json:"outputTokens"`
	USD          float64         `json:"usd"`
}

func month(t time.Time) string { return t.UTC().Format("2006-01") }

func nextMonth(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}

// Do sends one call within the budgets and records its usage.
func (s *Service) Do(ctx context.Context, c Call) (Result, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return Result{}, err
	}
	name := c.Provider
	if name == "" {
		name = st.Default
	}
	if name == "" {
		return Result{}, fail(CodeUnconfigured, "no AI provider is set up; the owner adds one in Settings → AI")
	}
	p, ok := st.provider(name)
	if !ok {
		return Result{}, fail(CodeInvalid, "no AI provider named %s", name)
	}
	c.System, c.Input = s.opts.Mask(c.System), s.opts.Mask(c.Input)
	if len(c.Input) > MaxInput {
		return Result{}, fail(CodeInvalid, "the text is %d KB; ai.* take up to %d KB, so cut it first", len(c.Input)>>10, MaxInput>>10)
	}
	key := ""
	if p.KeySecret != "" {
		v, err := s.opts.Secrets.Get(ctx, "", p.KeySecret)
		if err != nil || v.Kind != vars.KindSecret {
			return Result{}, fail(CodeUnconfigured, "the key of AI provider %s (secret %s) is not set; the owner sets it in Settings → AI", p.Name, p.KeySecret)
		}
		key = v.Value
	}
	r, maxOut, err := s.reserve(ctx, st, c, p)
	if err != nil {
		return Result{}, err
	}
	defer s.release(r)
	callCtx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	resp, err := s.send(callCtx, p, key, request{system: c.System, input: c.Input, schema: c.Schema, maxTokens: maxOut})
	if err != nil && callCtx.Err() != nil && ctx.Err() == nil {
		err = fail(CodeTimeout, "%s did not answer within %s", p.Name, s.opts.Timeout)
	}
	if err != nil {
		err = s.scrub(err, key)
	}
	res := Result{Provider: p.Name, Model: p.Model, InputTokens: resp.in, OutputTokens: resp.out}
	micros := p.cost(resp.in, resp.out)
	res.USD = float64(micros) / 1e6
	if err == nil && c.Schema != nil {
		res.JSON, err = decodeStructured(resp.text, c.Schema)
	} else {
		res.Text = strings.TrimSpace(resp.text)
	}
	s.record(context.WithoutCancel(ctx), c, p, resp, micros, err)
	if err != nil {
		return res, err
	}
	return res, nil
}

func (s *Service) scrub(err error, key string) error {
	var e *Error
	if !errors.As(err, &e) {
		e = fail(CodeProvider, "%v", err)
	}
	msg := e.Message
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "***")
	}
	msg = s.opts.Mask(msg)
	if utf8.RuneCountInString(msg) > maxErrorText {
		msg = string([]rune(msg)[:maxErrorText-1]) + "…"
	}
	return &Error{Code: e.Code, Message: msg}
}

func (s *Service) record(ctx context.Context, c Call, p Provider, resp response, micros int64, err error) {
	now := s.opts.Now().UTC()
	status, text := "ok", ""
	if err != nil {
		status, text = Code(err), err.Error()
	}
	if dbErr := s.opts.DB.AddAIUsage(ctx, db.AddAIUsageParams{
		At: now, Month: month(now), Script: c.Script, Run: c.Run, Op: c.Op, Provider: p.Name, Model: p.Model,
		InputTokens: resp.in, OutputTokens: resp.out, CostMicros: micros, Status: status, Error: text,
	}); dbErr != nil {
		s.opts.Logger.Error("ai usage not saved", "err", dbErr)
	}
	if dbErr := s.opts.DB.PruneAIUsage(ctx, now.Add(-retention)); dbErr != nil {
		s.opts.Logger.Warn("ai usage not pruned", "err", dbErr)
	}
	s.opts.Logger.Info("ai.call", "op", c.Op, "script", c.Script, "run", c.Run, "provider", p.Name, "model", p.Model,
		"inputTokens", resp.in, "outputTokens", resp.out, "status", status)
}

func estimate(c Call) int64 {
	return int64(len(c.System)+len(c.Input))/3 + 32
}

func (s *Service) reserve(ctx context.Context, st Config, c Call, p Provider) (*reservation, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Now()
	m := month(now)
	in := estimate(c)
	maxOut := int64(c.MaxTokens)
	type scope struct {
		label string
		limit Limit
		used  db.AIUsageMonthRow
		match func(*reservation) bool
	}
	server, err := s.opts.DB.AIUsageMonth(ctx, m)
	if err != nil {
		return nil, 0, err
	}
	scopes := []scope{{label: "the server", limit: st.Server, used: server, match: func(*reservation) bool { return true }}}
	if c.Script != "" {
		row, err := s.opts.DB.AIUsageScriptMonth(ctx, db.AIUsageScriptMonthParams{Month: m, Script: c.Script})
		if err != nil {
			return nil, 0, err
		}
		scopes = append(scopes, scope{
			label: "script " + c.Script, limit: st.limit(c.Script), used: db.AIUsageMonthRow(row),
			match: func(r *reservation) bool { return r.script == c.Script },
		})
	}
	resets := nextMonth(now).Format("2006-01-02")
	for _, sc := range scopes {
		var heldTokens, heldMicros int64
		for r := range s.inflight {
			if sc.match(r) {
				heldTokens += r.tokens
				heldMicros += r.micros
			}
		}
		over := func(what string) error {
			return fail(CodeBudget, "%s used %s of its monthly AI budget for %s; it resets on %s (UTC), and the owner can raise it in Settings → AI", sc.label, what, m, resets)
		}
		if lt := sc.limit.Tokens; lt > 0 {
			room := lt - sc.used.Tokens - heldTokens - in
			if room < minOutput {
				return nil, 0, over(fmt.Sprintf("%d of %d tokens", sc.used.Tokens+heldTokens, lt))
			}
			maxOut = min(maxOut, room)
		}
		if lm := sc.limit.micros(); lm > 0 {
			room := lm - sc.used.CostMicros - heldMicros - p.cost(in, 0)
			spent := dollars(float64(sc.used.CostMicros+heldMicros)/1e6) + " of " + dollars(sc.limit.USD)
			switch {
			case room <= 0:
				return nil, 0, over(spent)
			case p.OutputPrice > 0:
				out := int64(float64(room) / p.OutputPrice)
				if out < minOutput {
					return nil, 0, over(spent)
				}
				maxOut = min(maxOut, out)
			}
		}
	}
	r := &reservation{script: c.Script, tokens: in + maxOut, micros: p.cost(in, maxOut)}
	s.inflight[r] = struct{}{}
	return r, int(maxOut), nil
}

func dollars(v float64) string {
	if v >= 1 {
		return fmt.Sprintf("$%.2f", v)
	}
	return "$" + strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64)
}

func (s *Service) release(r *reservation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, r)
}

// Test sends a tiny call to a provider as the owner; it counts toward the
// server budget.
func (s *Service) Test(ctx context.Context, provider string) (Result, error) {
	return s.Do(ctx, Call{Op: "test", Provider: provider, System: "Answer with the single word OK.", Input: "ping", MaxTokens: 1024})
}

type Totals struct {
	Tokens int64   `json:"tokens"`
	USD    float64 `json:"usd"`
	Calls  int64   `json:"calls"`
}

type ScriptUsage struct {
	Script string `json:"script" doc:"empty for the owner's tests"`
	Totals
	Limit Limit `json:"limit"`
}

type ModelUsage struct {
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	USD          float64 `json:"usd"`
	Calls        int64   `json:"calls"`
}

type UsageCall struct {
	At           time.Time `json:"at"`
	Script       string    `json:"script,omitempty"`
	Run          string    `json:"run,omitempty"`
	Op           string    `json:"op"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	USD          float64   `json:"usd"`
	Status       string    `json:"status" doc:"ok or the error code"`
	Error        string    `json:"error,omitempty"`
}

type Usage struct {
	Month    string        `json:"month" doc:"YYYY-MM in UTC"`
	ResetsAt time.Time     `json:"resetsAt"`
	Server   Totals        `json:"server"`
	Limit    Limit         `json:"limit" doc:"the server's monthly budget"`
	Scripts  []ScriptUsage `json:"scripts"`
	Models   []ModelUsage  `json:"models"`
	Calls    []UsageCall   `json:"calls" doc:"the month's latest calls, newest first"`
}

// ValidMonth says whether m is YYYY-MM.
func ValidMonth(m string) bool {
	_, err := time.Parse("2006-01", m)
	return err == nil
}

func (s *Service) Usage(ctx context.Context, m string) (Usage, error) {
	now := s.opts.Now()
	if m == "" {
		m = month(now)
	}
	start, err := time.Parse("2006-01", m)
	if err != nil {
		return Usage{}, fmt.Errorf("%w: month is YYYY-MM", ErrInvalid)
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return Usage{}, err
	}
	total, err := s.opts.DB.AIUsageMonth(ctx, m)
	if err != nil {
		return Usage{}, err
	}
	out := Usage{
		Month: m, ResetsAt: nextMonth(start), Server: Totals{Tokens: total.Tokens, USD: float64(total.CostMicros) / 1e6, Calls: total.Calls},
		Limit: st.Server, Scripts: []ScriptUsage{}, Models: []ModelUsage{}, Calls: []UsageCall{},
	}
	scripts, err := s.opts.DB.AIUsageByScript(ctx, m)
	if err != nil {
		return Usage{}, err
	}
	for _, r := range scripts {
		u := ScriptUsage{Script: r.Script, Tokens: r.Tokens, USD: float64(r.CostMicros) / 1e6, Calls: r.Calls}
		if r.Script != "" {
			u.Limit = st.limit(r.Script)
		}
		out.Scripts = append(out.Scripts, u)
	}
	models, err := s.opts.DB.AIUsageByModel(ctx, m)
	if err != nil {
		return Usage{}, err
	}
	for _, r := range models {
		out.Models = append(out.Models, ModelUsage{
			Provider: r.Provider, Model: r.Model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, USD: float64(r.CostMicros) / 1e6, Calls: r.Calls,
		})
	}
	calls, err := s.opts.DB.ListAIUsage(ctx, db.ListAIUsageParams{Month: m, Limit: recentCalls})
	if err != nil {
		return Usage{}, err
	}
	for _, r := range calls {
		out.Calls = append(out.Calls, UsageCall{
			At: r.At.UTC(), Script: r.Script, Run: r.Run, Op: r.Op, Provider: r.Provider, Model: r.Model, InputTokens: r.InputTokens,
			OutputTokens: r.OutputTokens, USD: float64(r.CostMicros) / 1e6, Status: r.Status, Error: r.Error,
		})
	}
	return out, nil
}
