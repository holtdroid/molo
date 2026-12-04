// Package appblock keeps each device's list of apps agents and scripts may
// not act in or look at: default categories the owner can turn off, plus
// packages the owner blocks or lets through.
package appblock

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/db"
)

type Category string

const (
	Banking   Category = "banking"
	Passwords Category = "passwords"
	Molo      Category = "molo"
)

var Categories = []Category{Banking, Passwords, Molo}

const (
	ReasonOwner = "owner"
	maxPackages = 200
)

var ErrInvalid = errors.New("appblock: invalid")

var known = map[Category][]string{
	Banking: {
		"com.revolut.revolut", "com.paypal.android.p2pmobile", "com.venmo", "com.squareup.cash", "com.transferwise.android",
		"de.number26.android", "co.uk.getmondo", "com.chase.sig.android", "com.wf.wellsfargomobile", "com.citi.citimobile",
		"com.infonow.bofa", "com.konylabs.capitalone", "com.idamob.tinkoff.android", "com.myklarnamobile",
		"com.google.android.apps.walletnfcrel", "com.samsung.android.spay", "com.coinbase.android", "com.binance.dev",
		"io.metamask", "com.wallet.crypto.trustapp", "com.ledger.live", "exodusmovement.exodus", "piuk.blockchain.android",
	},
	Passwords: {
		"com.x8bit.bitwarden", "com.agilebits.onepassword", "com.onepassword.android", "com.lastpass.lpandroid",
		"com.dashlane", "keepass2android.keepass2android", "keepass2android.keepass2android_nonet",
		"com.kunzisoft.keepass.free", "com.kunzisoft.keepass.libre", "proton.android.pass", "com.callpod.android_apps.keeper",
		"io.enpass.app", "com.nordpass.android.app.password.manager", "com.google.android.apps.authenticator2",
		"com.azure.authenticator", "com.authy.authy", "com.beemdevelopment.aegis", "org.fedorahosted.freeotp",
	},
}

// moloPrefix is the namespace of Molo's own apps in the guest (molo-bridge).
const moloPrefix = "dev.molo."

// Blocklist is one device's block list.
type Blocklist struct {
	Categories []Category `json:"categories" enum:"banking,passwords,molo" doc:"default categories that are on: banking (banks, payment and crypto wallets), passwords (password managers and authenticators), molo (Molo's own apps in the device)"`
	Blocked    []string   `json:"blocked" doc:"packages the owner blocked on top of the categories"`
	Allowed    []string   `json:"allowed" doc:"packages the owner lets agents use although a category matches them"`
}

// Default has every category on.
func Default() Blocklist {
	return Blocklist{Categories: slices.Clone(Categories), Blocked: []string{}, Allowed: []string{}}
}

// Match says why pkg is blocked: a category, "owner", or "" when it isn't.
func (l Blocklist) Match(pkg string) string {
	if pkg == "" {
		return ""
	}
	if slices.Contains(l.Blocked, pkg) {
		return ReasonOwner
	}
	if slices.Contains(l.Allowed, pkg) {
		return ""
	}
	for _, c := range l.Categories {
		if InCategory(c, pkg) {
			return string(c)
		}
	}
	return ""
}

// Empty says nothing can match, so callers may skip looking up the
// foreground app.
func (l Blocklist) Empty() bool { return len(l.Categories) == 0 && len(l.Blocked) == 0 }

// InCategory matches pkg against the category's known packages and, for
// banking, any name segment containing "bank".
func InCategory(c Category, pkg string) bool {
	if slices.Contains(known[c], pkg) {
		return true
	}
	switch c {
	case Molo:
		return strings.HasPrefix(pkg, moloPrefix)
	case Banking:
		for seg := range strings.SplitSeq(strings.ToLower(pkg), ".") {
			if strings.Contains(seg, "bank") {
				return true
			}
		}
	}
	return false
}

func (l Blocklist) normalize() (Blocklist, error) {
	out := Blocklist{Categories: []Category{}, Blocked: []string{}, Allowed: []string{}}
	for _, c := range l.Categories {
		if !slices.Contains(Categories, c) {
			return out, fmt.Errorf("%w: category %q; categories: banking, passwords, molo", ErrInvalid, c)
		}
		if !slices.Contains(out.Categories, c) {
			out.Categories = append(out.Categories, c)
		}
	}
	for _, src := range []struct {
		in  []string
		out *[]string
	}{{l.Blocked, &out.Blocked}, {l.Allowed, &out.Allowed}} {
		for _, p := range src.in {
			p = strings.TrimSpace(p)
			if err := apps.Valid(p); err != nil {
				return out, fmt.Errorf("%w: %q is not a package name", ErrInvalid, p)
			}
			if !slices.Contains(*src.out, p) {
				*src.out = append(*src.out, p)
			}
		}
		if len(*src.out) > maxPackages {
			return out, fmt.Errorf("%w: at most %d packages per list", ErrInvalid, maxPackages)
		}
		slices.Sort(*src.out)
	}
	for _, p := range out.Blocked {
		if slices.Contains(out.Allowed, p) {
			return out, fmt.Errorf("%w: %s is both blocked and allowed", ErrInvalid, p)
		}
	}
	slices.SortFunc(out.Categories, func(a, b Category) int { return slices.Index(Categories, a) - slices.Index(Categories, b) })
	return out, nil
}

// Store keeps the lists in sqlite with a cache; a device without a row has
// the default list.
type Store struct {
	db    *db.DB
	now   func() time.Time
	mu    sync.Mutex
	cache map[string]Blocklist
}

func New(d *db.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: d, now: now, cache: map[string]Blocklist{}}
}

func (s *Store) Get(ctx context.Context, device string) (Blocklist, error) {
	s.mu.Lock()
	l, ok := s.cache[device]
	s.mu.Unlock()
	if ok {
		return clone(l), nil
	}
	row, err := s.db.GetAppBlocks(ctx, device)
	l = Default()
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Blocklist{}, err
	default:
		if json.Unmarshal([]byte(row.Categories), &l.Categories) != nil ||
			json.Unmarshal([]byte(row.Blocked), &l.Blocked) != nil ||
			json.Unmarshal([]byte(row.Allowed), &l.Allowed) != nil {
			return Blocklist{}, fmt.Errorf("appblock: the list of %s is unreadable", device)
		}
	}
	s.mu.Lock()
	s.cache[device] = l
	s.mu.Unlock()
	return clone(l), nil
}

func (s *Store) Put(ctx context.Context, device string, l Blocklist) (Blocklist, error) {
	l, err := l.normalize()
	if err != nil {
		return Blocklist{}, err
	}
	cats, _ := json.Marshal(l.Categories)
	blocked, _ := json.Marshal(l.Blocked)
	allowed, _ := json.Marshal(l.Allowed)
	if err := s.db.PutAppBlocks(ctx, db.PutAppBlocksParams{
		DeviceID: device, Categories: string(cats), Blocked: string(blocked), Allowed: string(allowed), UpdatedAt: s.now().UTC(),
	}); err != nil {
		return Blocklist{}, err
	}
	s.mu.Lock()
	s.cache[device] = l
	s.mu.Unlock()
	return clone(l), nil
}

// Forget drops a deleted device's list.
func (s *Store) Forget(ctx context.Context, device string) error {
	s.mu.Lock()
	delete(s.cache, device)
	s.mu.Unlock()
	return s.db.DeleteAppBlocks(ctx, device)
}

// Blocked says why the device's foreground app pkg is blocked, or "".
func (s *Store) Blocked(ctx context.Context, device, pkg string) (string, error) {
	l, err := s.Get(ctx, device)
	if err != nil {
		return "", err
	}
	return l.Match(pkg), nil
}

func clone(l Blocklist) Blocklist {
	return Blocklist{Categories: slices.Clone(l.Categories), Blocked: slices.Clone(l.Blocked), Allowed: slices.Clone(l.Allowed)}
}

// TrafficClosed says why agents and scripts may not read a device's traffic.
type TrafficClosed struct {
	App    string
	Reason string
}

func (e *TrafficClosed) Error() string {
	return fmt.Sprintf("traffic on this device is closed to agents and scripts: %s is installed and on its block list (%s), and flows don't say which app sent them; the owner lets the app through in the device's Agent tab or uninstalls it", e.App, e.Reason)
}

// Traffic decides what agents and scripts may see of a device's traffic.
// Flows carry no package or uid, so a blocked app among the installed
// packages closes all of it; the molo category doesn't count here, since
// Molo's own apps ship in the guest image and hold none of the owner's
// secrets; otherwise only flows a WebView marked with a
// blocked package in X-Requested-With are dropped, such as those an app
// uninstalled since left in the agent's ring.
func (s *Store) Traffic(ctx context.Context, device string, installed func(context.Context) ([]string, error)) (func(contract.DevToolsRequest) bool, error) {
	l, err := s.Get(ctx, device)
	if err != nil {
		return nil, err
	}
	l.Categories = slices.DeleteFunc(l.Categories, func(c Category) bool { return c == Molo })
	if l.Empty() {
		return nil, nil
	}
	pkgs, err := installed(ctx)
	if err != nil {
		return nil, fmt.Errorf("checking the device's apps against its block list: %w", err)
	}
	for _, pkg := range pkgs {
		if why := l.Match(pkg); why != "" {
			return nil, &TrafficClosed{App: pkg, Reason: why}
		}
	}
	return func(f contract.DevToolsRequest) bool { return l.Match(requestedWith(f)) != "" }, nil
}

func requestedWith(f contract.DevToolsRequest) string {
	for k, v := range f.RequestHeaders {
		if strings.EqualFold(k, "X-Requested-With") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
