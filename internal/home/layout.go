package home

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/db"
)

var (
	ErrStale   = errors.New("home: the layout changed meanwhile")
	ErrInvalid = errors.New("home: invalid layout")
)

const (
	NewAppsSection = "new"
	NewAppsAZ      = "az"

	maxSections    = 24
	maxSectionName = 40
	maxPackages    = 1000
)

type LauncherSection struct {
	Name     string   `json:"name" maxLength:"40"`
	Packages []string `json:"packages"`
}

// Layout is the owner's arrangement of a device's home screen: named sections
// of packages in order. Every launchable app is shown; the ones in no section
// go to New (when NewApps is "new" and the package isn't in Known) or to the
// A–Z rest.
type LauncherLayout struct {
	Version  int64             `json:"version"`
	Sections []LauncherSection `json:"sections"`
	NewApps  string            `json:"newApps,omitempty" enum:"new,az" doc:"where apps in no section go: new (a New group until opened) or az (straight into A–Z); empty is new"`
	Known    []string          `json:"-"`
}

// Check normalizes the owner's sections: trimmed unique names, valid
// packages, each package in one section only.
func (l *LauncherLayout) Check() error {
	if len(l.Sections) > maxSections {
		return fmt.Errorf("%w: at most %d sections", ErrInvalid, maxSections)
	}
	l.NewApps = cmp.Or(l.NewApps, NewAppsSection)
	if l.NewApps != NewAppsSection && l.NewApps != NewAppsAZ {
		return fmt.Errorf("%w: newApps is new or az", ErrInvalid)
	}
	names := map[string]bool{}
	seen := map[string]bool{}
	total := 0
	for i := range l.Sections {
		s := &l.Sections[i]
		s.Name = strings.Join(strings.Fields(s.Name), " ")
		key := strings.ToLower(s.Name)
		switch {
		case s.Name == "":
			return fmt.Errorf("%w: section %d has no name", ErrInvalid, i+1)
		case len([]rune(s.Name)) > maxSectionName:
			return fmt.Errorf("%w: section names are at most %d characters", ErrInvalid, maxSectionName)
		case names[key]:
			return fmt.Errorf("%w: two sections are named %q", ErrInvalid, s.Name)
		}
		names[key] = true
		pkgs := s.Packages[:0:0]
		for _, p := range s.Packages {
			if err := apps.Valid(p); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalid, err)
			}
			if !seen[p] {
				seen[p] = true
				pkgs = append(pkgs, p)
			}
		}
		s.Packages = pkgs
		total += len(pkgs)
	}
	if total > maxPackages {
		return fmt.Errorf("%w: at most %d packages", ErrInvalid, maxPackages)
	}
	return nil
}

type LauncherApp struct {
	Package string `json:"package"`
	Label   string `json:"label"`
	New     bool   `json:"new,omitempty"`
}

type LauncherGroup struct {
	Name string        `json:"name"`
	Kind string        `json:"kind" enum:"new,section,rest"`
	Apps []LauncherApp `json:"apps"`
}

// Groups arranges the launchable packages by the layout: New first, then the
// owner's sections in order, then everything else A–Z by label. Packages the
// layout names but the device lacks are left out; empty sections stay so the
// owner sees them.
func Groups(l LauncherLayout, launchable []string, labels map[string]string) []LauncherGroup {
	label := func(p string) string { return cmp.Or(labels[p], Fallback(p)) }
	have := map[string]bool{}
	for _, p := range launchable {
		if !Hidden(p) {
			have[p] = true
		}
	}
	known := map[string]bool{}
	for _, p := range l.Known {
		known[p] = true
	}
	placed := map[string]bool{}
	var sections []LauncherGroup
	for _, s := range l.Sections {
		g := LauncherGroup{Name: s.Name, Kind: "section", Apps: []LauncherApp{}}
		for _, p := range s.Packages {
			if have[p] && !placed[p] {
				placed[p] = true
				g.Apps = append(g.Apps, LauncherApp{Package: p, Label: label(p)})
			}
		}
		sections = append(sections, g)
	}
	fresh := LauncherGroup{Name: "New", Kind: "new", Apps: []LauncherApp{}}
	rest := LauncherGroup{Name: "Everything else", Kind: "rest", Apps: []LauncherApp{}}
	for p := range have {
		switch {
		case placed[p]:
		case l.NewApps != NewAppsAZ && !known[p]:
			fresh.Apps = append(fresh.Apps, LauncherApp{Package: p, Label: label(p), New: true})
		default:
			rest.Apps = append(rest.Apps, LauncherApp{Package: p, Label: label(p)})
		}
	}
	byLabel := func(a, b LauncherApp) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), cmp.Compare(a.Package, b.Package))
	}
	slices.SortFunc(fresh.Apps, byLabel)
	slices.SortFunc(rest.Apps, byLabel)
	var out []LauncherGroup
	if len(fresh.Apps) > 0 {
		out = append(out, fresh)
	}
	out = append(out, sections...)
	if len(rest.Apps) > 0 || len(sections) == 0 {
		out = append(out, rest)
	}
	return out
}

// Hidden reports the packages a home screen never shows: Molo Home itself and
// the stock launcher it replaces.
func Hidden(pkg string) bool {
	return pkg == Package || pkg == "com.android.launcher3"
}

// Fallback is a readable name for a package whose label isn't known yet:
// com.example.notes → Notes.
func Fallback(pkg string) string {
	if l, ok := systemLabels[pkg]; ok {
		return l
	}
	last := strings.ReplaceAll(pkg[strings.LastIndexByte(pkg, '.')+1:], "_", " ")
	if last == "" {
		return pkg
	}
	return strings.ToUpper(last[:1]) + last[1:]
}

var systemLabels = map[string]string{
	"com.android.camera2":        "Camera",
	"com.android.deskclock":      "Clock",
	"com.android.documentsui":    "Files",
	"com.android.gallery3d":      "Gallery",
	"com.android.quicksearchbox": "Search",
	"org.chromium.webview_shell": "WebView Shell",
}

// Store keeps one layout per device in sqlite.
type Store struct {
	DB  *db.DB
	Now func() time.Time
}

type stored struct {
	Sections []LauncherSection `json:"sections"`
	NewApps  string            `json:"newApps"`
	Known    []string          `json:"known"`
}

// Get returns the device's layout; ok is false when the owner never made
// one.
func (s *Store) Get(ctx context.Context, id string) (l LauncherLayout, ok bool, err error) {
	row, err := s.DB.GetHomeLayout(ctx, id)
	if db.IsNotFound(err) {
		return LauncherLayout{Sections: []LauncherSection{}, NewApps: NewAppsSection}, false, nil
	}
	if err != nil {
		return LauncherLayout{}, false, err
	}
	var st stored
	if err := json.Unmarshal([]byte(row.Layout), &st); err != nil {
		return LauncherLayout{}, false, err
	}
	if st.Sections == nil {
		st.Sections = []LauncherSection{}
	}
	return LauncherLayout{Version: row.Version, Sections: st.Sections, NewApps: cmp.Or(st.NewApps, NewAppsSection), Known: st.Known}, true, nil
}

// Put saves l when the stored version is still l.Version and returns the new
// version; Known is kept from the stored layout unless l carries one.
func (s *Store) Put(ctx context.Context, id string, l LauncherLayout) (int64, error) {
	if err := l.Check(); err != nil {
		return 0, err
	}
	var next int64
	err := s.DB.Tx(ctx, func(q *db.Queries) error {
		row, err := q.GetHomeLayout(ctx, id)
		cur := int64(0)
		switch {
		case db.IsNotFound(err):
		case err != nil:
			return err
		default:
			cur = row.Version
			if l.Known == nil {
				var st stored
				_ = json.Unmarshal([]byte(row.Layout), &st)
				l.Known = st.Known
			}
		}
		if cur != l.Version {
			return ErrStale
		}
		b, err := json.Marshal(stored{Sections: l.Sections, NewApps: l.NewApps, Known: l.Known})
		if err != nil {
			return err
		}
		next = cur + 1
		return q.PutHomeLayout(ctx, db.PutHomeLayoutParams{DeviceID: id, Version: next, Layout: string(b), UpdatedAt: s.now()})
	})
	return next, err
}

// Seed marks the apps a device has when its home screen is first shown as
// known, so only later installs count as new. Seeded layouts are left alone.
func (s *Store) Seed(ctx context.Context, id string, pkgs ...string) error {
	return s.know(ctx, id, true, pkgs)
}

// Know adds packages to Known so they no longer count as new. Before Seed it
// does nothing: seeding knows every app anyway.
func (s *Store) Know(ctx context.Context, id string, pkgs ...string) error {
	return s.know(ctx, id, false, pkgs)
}

// Seeded reports whether the layout went through Seed.
func (l LauncherLayout) Seeded() bool { return l.Known != nil }

func (s *Store) know(ctx context.Context, id string, seed bool, pkgs []string) error {
	for range 3 {
		l, _, err := s.Get(ctx, id)
		if err != nil {
			return err
		}
		if l.Seeded() == seed {
			return nil
		}
		set := map[string]bool{}
		for _, p := range l.Known {
			set[p] = true
		}
		added := seed
		if seed {
			l.Known = []string{}
		}
		for _, p := range pkgs {
			if !set[p] && apps.Valid(p) == nil {
				l.Known = append(l.Known, p)
				set[p] = true
				added = true
			}
		}
		if !added {
			return nil
		}
		slices.Sort(l.Known)
		if _, err := s.Put(ctx, id, l); !errors.Is(err, ErrStale) {
			return err
		}
	}
	return ErrStale
}

func (s *Store) Delete(ctx context.Context, id string) error {
	err := s.DB.DeleteHomeLayout(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
