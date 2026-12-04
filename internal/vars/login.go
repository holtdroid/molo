package vars

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/db"
)

const (
	KindLogin = Kind("login")

	maxTitle    = 200
	maxUsername = 500
	maxPassword = 1024
	maxNotes    = 4 << 10
	maxBindings = 20
)

// Login is a password entry with every field in plain text: it goes only to
// the owner's reveal and to login.fill on a device.
type Login struct {
	Title    string   `json:"title"`
	Username string   `json:"username,omitempty"`
	Password string   `json:"password"`
	TOTP     string   `json:"totp,omitempty"`
	Notes    string   `json:"notes,omitempty"`
	Apps     []string `json:"apps,omitempty"`
	Sites    []string `json:"sites,omitempty"`
}

// LoginMeta is what agents and the panel's list see of an entry.
type LoginMeta struct {
	Title    string   `json:"title"`
	Username string   `json:"username,omitempty"`
	Apps     []string `json:"apps" nullable:"false"`
	Sites    []string `json:"sites" nullable:"false"`
	HasTOTP  bool     `json:"hasTotp"`
	HasNotes bool     `json:"hasNotes"`
}

func (l Login) Meta() LoginMeta {
	return LoginMeta{
		Title: l.Title, Username: l.Username, Apps: nonNil(l.Apps), Sites: nonNil(l.Sites),
		HasTOTP: l.TOTP != "", HasNotes: l.Notes != "",
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// LoginInput creates or edits an entry. An empty Password keeps the stored
// one; a nil TOTP or Notes keeps the stored value and "" clears it.
type LoginInput struct {
	Script   string
	Name     string
	Title    string
	Username string
	Password string
	TOTP     *string
	Notes    *string
	Apps     []string
	Sites    []string
}

// Origin normalises a site to scheme://host[:port].
func Origin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return "", fmt.Errorf("%w: a site is an origin like https://example.dev", ErrInvalid)
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), nil
}

func normalizeLogin(l Login) (Login, error) {
	l.Title = strings.TrimSpace(l.Title)
	l.Username = strings.TrimSpace(l.Username)
	switch {
	case l.Title == "" || utf8.RuneCountInString(l.Title) > maxTitle:
		return l, fmt.Errorf("%w: a title is 1 to %d characters", ErrInvalid, maxTitle)
	case utf8.RuneCountInString(l.Username) > maxUsername:
		return l, fmt.Errorf("%w: a username is at most %d characters", ErrInvalid, maxUsername)
	case len(l.Password) < MinSecretLen || len(l.Password) > maxPassword:
		return l, fmt.Errorf("%w: a password is %d to %d characters so it can be masked", ErrInvalid, MinSecretLen, maxPassword)
	case len(l.Notes) > maxNotes:
		return l, fmt.Errorf("%w: notes are at most 4 KB", ErrInvalid)
	case len(l.Apps) > maxBindings || len(l.Sites) > maxBindings:
		return l, fmt.Errorf("%w: at most %d apps and %d sites", ErrInvalid, maxBindings, maxBindings)
	}
	if l.TOTP != "" {
		l.TOTP = strings.TrimSpace(l.TOTP)
		if _, err := ParseTOTP(l.TOTP); err != nil {
			return l, err
		}
	}
	var pkgs []string
	for _, p := range l.Apps {
		p = strings.TrimSpace(p)
		if err := apps.Valid(p); err != nil {
			return l, fmt.Errorf("%w: %q is not a package name like com.example.app", ErrInvalid, p)
		}
		if !slices.Contains(pkgs, p) {
			pkgs = append(pkgs, p)
		}
	}
	var sites []string
	for _, s := range l.Sites {
		o, err := Origin(s)
		if err != nil {
			return l, err
		}
		if !slices.Contains(sites, o) {
			sites = append(sites, o)
		}
	}
	l.Apps, l.Sites = pkgs, sites
	return l, nil
}

func decodeLogin(plain string) (Login, error) {
	var l Login
	if err := json.Unmarshal([]byte(plain), &l); err != nil {
		return l, ErrSealed
	}
	return l, nil
}

func (s *Store) storedLogin(ctx context.Context, sc, name string) (*Login, error) {
	row, err := s.db.GetVariable(ctx, db.GetVariableParams{Scope: sc, Name: name})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if Kind(row.Kind) != KindLogin {
		return nil, nil
	}
	plain, err := s.decrypt(row)
	if err != nil {
		return nil, err
	}
	l, err := decodeLogin(plain)
	return &l, err
}

func (s *Store) PutLogin(ctx context.Context, in LoginInput) (Variable, error) {
	if err := validateRef(in.Script, in.Name); err != nil {
		return Variable{}, err
	}
	sc := scope(in.Script)
	s.write.Lock()
	defer s.write.Unlock()
	old, err := s.storedLogin(ctx, sc, in.Name)
	if err != nil {
		return Variable{}, err
	}
	l := Login{Title: in.Title, Username: in.Username, Password: in.Password, Apps: in.Apps, Sites: in.Sites}
	if in.TOTP != nil {
		l.TOTP = *in.TOTP
	}
	if in.Notes != nil {
		l.Notes = *in.Notes
	}
	if old != nil {
		if l.Password == "" {
			l.Password = old.Password
		}
		if in.TOTP == nil {
			l.TOTP = old.TOTP
		}
		if in.Notes == nil {
			l.Notes = old.Notes
		}
	}
	if l, err = normalizeLogin(l); err != nil {
		return Variable{}, err
	}
	return s.putLogin(ctx, sc, in.Name, l)
}

func (s *Store) putLogin(ctx context.Context, sc, name string, l Login) (Variable, error) {
	plain, err := json.Marshal(l)
	if err != nil {
		return Variable{}, err
	}
	enc, err := seal(s.key, string(plain), aad(sc, name, KindLogin))
	if err != nil {
		return Variable{}, err
	}
	row := db.Variable{Scope: sc, Name: name, Kind: string(KindLogin), Ciphertext: enc, KeyID: s.keyID, UpdatedAt: s.now().UTC()}
	if err := s.db.PutVariable(ctx, db.PutVariableParams(row)); err != nil {
		return Variable{}, err
	}
	if err := s.db.FulfillVariableRequest(ctx, db.FulfillVariableRequestParams{Scope: sc, Name: name}); err != nil {
		return Variable{}, err
	}
	if err := s.reload(ctx); err != nil {
		return Variable{}, err
	}
	return s.public(row), nil
}

// Login resolves an entry for a script (its scope first, then the server's)
// or, with an empty script, the server scope only.
func (s *Store) Login(ctx context.Context, script, name string) (Login, error) {
	v, err := s.Get(ctx, script, name)
	if err != nil {
		return Login{}, err
	}
	if v.Kind != KindLogin {
		return Login{}, fmt.Errorf("%w: %s is a %s, not a login", ErrInvalid, name, v.Kind)
	}
	return decodeLogin(v.Value)
}

// LoginAt reads the entry stored in exactly this scope, for the owner.
func (s *Store) LoginAt(ctx context.Context, script, name string) (Login, error) {
	l, err := s.storedLogin(ctx, scope(script), name)
	if err != nil {
		return Login{}, err
	}
	if l == nil {
		return Login{}, ErrNotFound
	}
	return *l, nil
}

// Code is the entry's current TOTP code and when it expires.
func (l Login) Code(now time.Time) (string, time.Time, error) {
	if l.TOTP == "" {
		return "", time.Time{}, fmt.Errorf("%w: %s has no TOTP", ErrNotFound, l.Title)
	}
	t, err := ParseTOTP(l.TOTP)
	if err != nil {
		return "", time.Time{}, err
	}
	return t.Code(now), t.ValidUntil(now), nil
}

func validateRef(script, name string) error {
	switch {
	case !namePattern.MatchString(name):
		return fmt.Errorf("%w: a name is A–Z, 0–9 and _, starts with a letter, at most 64 characters", ErrInvalid)
	case script != "" && !scriptPattern.MatchString(script):
		return fmt.Errorf("%w: a script slug is a–z, 0–9 and -, at most 64 characters", ErrInvalid)
	}
	return nil
}

// ImportResult reports a CSV import: the names it created and the rows it
// skipped, by line.
type ImportResult struct {
	Format   string        `json:"format" enum:"bitwarden,1password,chrome"`
	Imported []string      `json:"imported" nullable:"false"`
	Skipped  []SkippedLine `json:"skipped" nullable:"false"`
}

type SkippedLine struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Import adds the entries of a password manager's CSV export as new logins
// in the server scope; names come from titles and never replace an entry.
func (s *Store) Import(ctx context.Context, data []byte) (ImportResult, error) {
	format, rows, skipped, err := ParseCSV(data)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Format: format, Imported: []string{}, Skipped: skipped}
	s.write.Lock()
	defer s.write.Unlock()
	existing, err := s.db.ListVariables(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	taken := map[string]bool{}
	for _, r := range existing {
		if r.Scope == ScopeServer {
			taken[r.Name] = true
		}
	}
	for _, r := range rows {
		l, err := normalizeLogin(r.Login)
		if err != nil {
			res.Skipped = append(res.Skipped, SkippedLine{Line: r.Line, Reason: strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
			continue
		}
		name := uniqueName(NameFor(l.Title), taken)
		taken[name] = true
		plain, err := json.Marshal(l)
		if err != nil {
			return res, err
		}
		enc, err := seal(s.key, string(plain), aad(ScopeServer, name, KindLogin))
		if err != nil {
			return res, err
		}
		if err := s.db.PutVariable(ctx, db.PutVariableParams{
			Scope: ScopeServer, Name: name, Kind: string(KindLogin), Ciphertext: enc, KeyID: s.keyID, UpdatedAt: s.now().UTC(),
		}); err != nil {
			return res, err
		}
		if err := s.db.FulfillVariableRequest(ctx, db.FulfillVariableRequestParams{Scope: ScopeServer, Name: name}); err != nil {
			return res, err
		}
		res.Imported = append(res.Imported, name)
	}
	slices.SortFunc(res.Skipped, func(a, b SkippedLine) int { return a.Line - b.Line })
	return res, s.reload(ctx)
}

// NameFor turns a title into a variable name: GitHub (work) → GITHUB_WORK.
func NameFor(title string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToUpper(title) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			under = false
		} else if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	name := strings.TrimRight(b.String(), "_")
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		name = "LOGIN_" + name
	}
	return strings.TrimRight(name[:min(len(name), 56)], "_")
}

func uniqueName(base string, taken map[string]bool) string {
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s_%d", base, i); !taken[n] {
			return n
		}
	}
}

// ValueRequest is an agent's ask for a value only the owner can set.
type ValueRequest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Kind        Kind      `json:"kind" enum:"var,secret,login"`
	Script      string    `json:"script,omitempty"`
	Why         string    `json:"why"`
	Apps        []string  `json:"apps" nullable:"false"`
	Sites       []string  `json:"sites" nullable:"false"`
	RequestedBy string    `json:"requestedBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

type RequestInput struct {
	Script string
	Name   string
	Kind   Kind
	Why    string
	Apps   []string
	Sites  []string
	By     string
}

const (
	maxRequests = 50
	maxWhy      = 500
)

// Ask records or refreshes a request; setting the value fulfils it.
func (s *Store) Ask(ctx context.Context, in RequestInput) (ValueRequest, error) {
	if err := validateRef(in.Script, in.Name); err != nil {
		return ValueRequest{}, err
	}
	in.Why = strings.TrimSpace(in.Why)
	switch {
	case in.Kind != KindVar && in.Kind != KindSecret && in.Kind != KindLogin:
		return ValueRequest{}, fmt.Errorf("%w: kind is var, secret or login", ErrInvalid)
	case in.Why == "" || utf8.RuneCountInString(in.Why) > maxWhy:
		return ValueRequest{}, fmt.Errorf("%w: why is 1 to %d characters: what the value is for", ErrInvalid, maxWhy)
	}
	probe := Login{Title: "x", Password: "xxxx", Apps: in.Apps, Sites: in.Sites}
	probe, err := normalizeLogin(probe)
	if err != nil {
		return ValueRequest{}, err
	}
	if in.Kind != KindLogin && (len(probe.Apps) > 0 || len(probe.Sites) > 0) {
		return ValueRequest{}, fmt.Errorf("%w: apps and sites are for kind login", ErrInvalid)
	}
	s.write.Lock()
	defer s.write.Unlock()
	open, err := s.db.ListVariableRequests(ctx)
	if err != nil {
		return ValueRequest{}, err
	}
	sc := scope(in.Script)
	id := "vr_" + randomID()
	at := slices.IndexFunc(open, func(r db.VariableRequest) bool { return r.Scope == sc && r.Name == in.Name })
	if at >= 0 {
		id = open[at].ID
	} else if len(open) >= maxRequests {
		return ValueRequest{}, fmt.Errorf("%w: %d requests already wait for the owner; let them answer first", ErrInvalid, len(open))
	}
	appsJSON, _ := json.Marshal(nonNil(probe.Apps))
	sitesJSON, _ := json.Marshal(nonNil(probe.Sites))
	row := db.VariableRequest{
		ID: id, Scope: sc, Name: in.Name, Kind: string(in.Kind), Why: in.Why,
		Apps: string(appsJSON), Sites: string(sitesJSON), RequestedBy: clipRunes(in.By, 80), CreatedAt: s.now().UTC(),
	}
	if err := s.db.PutVariableRequest(ctx, db.PutVariableRequestParams(row)); err != nil {
		return ValueRequest{}, err
	}
	return requestOf(row), nil
}

func (s *Store) Requests(ctx context.Context) ([]ValueRequest, error) {
	rows, err := s.db.ListVariableRequests(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ValueRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, requestOf(r))
	}
	return out, nil
}

func (s *Store) Dismiss(ctx context.Context, id string) error {
	n, err := s.db.DeleteVariableRequest(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func requestOf(r db.VariableRequest) ValueRequest {
	out := ValueRequest{ID: r.ID, Name: r.Name, Kind: Kind(r.Kind), Why: r.Why, RequestedBy: r.RequestedBy, CreatedAt: r.CreatedAt.UTC()}
	if r.Scope != ScopeServer {
		out.Script = scriptOf(r.Scope)
	}
	_ = json.Unmarshal([]byte(r.Apps), &out.Apps)
	_ = json.Unmarshal([]byte(r.Sites), &out.Sites)
	out.Apps, out.Sites = nonNil(out.Apps), nonNil(out.Sites)
	return out
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
