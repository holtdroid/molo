package widgets

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/studio"
)

const (
	DocWidget = "widget"
	DocWallet = "wallet"
)

var (
	ErrNotFound = errors.New("widgets: not found")
	ErrInvalid  = errors.New("widgets: invalid")
)

// Store keeps widget and wallet card definitions in studio.git
// (widgets/<id>.json, wallet/<id>.json, icons/<name>.svg) and the data
// scripts write for them in sqlite.
type Store struct {
	files    *studio.Studio
	db       *db.DB
	now      func() time.Time
	AppIcons AppIcons
	dataMu   sync.Mutex
}

func NewStore(files *studio.Studio, d *db.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{files: files, db: d, now: now}
}

type Item struct {
	Kind      string          `json:"kind" enum:"widget,wallet"`
	ID        string          `json:"id"`
	Title     string          `json:"title" doc:"the widget's title or the card's program"`
	Spec      json.RawMessage `json:"spec" doc:"the definition: docs/agent-platform.md §6.1 and §6.4"`
	Data      Data            `json:"data" doc:"what scripts wrote with widget.set or wallet.update"`
	UpdatedAt *time.Time      `json:"updatedAt,omitempty" doc:"when the data last changed"`
	UpdatedBy string          `json:"updatedBy,omitempty"`
}

type Saved struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Rev     string `json:"rev"`
	Changed bool   `json:"changed"`
}

func dir(kind string) (string, error) {
	switch kind {
	case DocWidget:
		return "widgets", nil
	case DocWallet:
		return "wallet", nil
	}
	return "", fmt.Errorf("%w: kind is widget or wallet, got %q", ErrInvalid, kind)
}

func docPath(kind, id string) (string, error) {
	d, err := dir(kind)
	if err != nil {
		return "", err
	}
	if !slugRe.MatchString(id) {
		return "", fmt.Errorf("%w: id must match %s, got %q", ErrInvalid, slugRe, id)
	}
	return d + "/" + id + ".json", nil
}

// Parse checks a definition of the given kind (empty: from its "kind"
// field) and returns it with its id set to id when the spec has none.
func Parse(kind, id string, spec []byte) (any, error) {
	if kind == "" {
		k, err := Kind(spec)
		if err != nil {
			return nil, fmt.Errorf("%w: spec is not a JSON object: %w", ErrInvalid, err)
		}
		kind = k
	}
	switch kind {
	case DocWidget:
		var probe struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(spec, &probe)
		if probe.ID == "" && id != "" {
			spec = withID(spec, id)
		}
		w, err := ParseWidget(spec)
		if err != nil {
			return nil, err
		}
		if id != "" && w.ID != id {
			return nil, fmt.Errorf("%w: spec.id %q differs from id %q", ErrInvalid, w.ID, id)
		}
		return w, nil
	case DocWallet:
		c, err := ParseWallet(spec)
		if err != nil {
			return nil, err
		}
		if c.ID != "" && id != "" && c.ID != id {
			return nil, fmt.Errorf("%w: spec.id %q differs from id %q", ErrInvalid, c.ID, id)
		}
		c.ID = cmp.Or(c.ID, id)
		return c, nil
	}
	return nil, fmt.Errorf(`%w: kind is "widget" or "wallet", got %q`, ErrInvalid, kind)
}

func withID(spec []byte, id string) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(spec, &m) != nil {
		return spec
	}
	m["id"], _ = json.Marshal(id)
	out, err := json.Marshal(m)
	if err != nil {
		return spec
	}
	return out
}

// Save validates a definition and commits it.
func (s *Store) Save(kind, id string, spec []byte, author, note string) (Saved, error) {
	p, err := docPath(kind, id)
	if err != nil {
		return Saved{}, err
	}
	if k, err := Kind(spec); err == nil && k != kind {
		return Saved{}, fmt.Errorf("%w: spec is a %s, not a %s", ErrInvalid, k, kind)
	}
	doc, err := Parse(kind, id, spec)
	if err != nil {
		return Saved{}, err
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return Saved{}, err
	}
	rev, changed, err := s.files.WriteFile(p, append(out, '\n'), author, note)
	if err != nil {
		return Saved{}, err
	}
	return Saved{Kind: kind, ID: id, Rev: rev, Changed: changed}, nil
}

// SaveIcon sanitizes an SVG and commits it as icons/<name>.svg.
func (s *Store) SaveIcon(name string, svg []byte, author, note string) (Saved, error) {
	if !slugRe.MatchString(name) {
		return Saved{}, fmt.Errorf("%w: icon name must match %s, got %q", ErrInvalid, slugRe, name)
	}
	clean, err := SanitizeSVG(svg)
	if err != nil {
		return Saved{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	rev, changed, err := s.files.WriteFile("icons/"+name+".svg", clean.Bytes(), author, note)
	if err != nil {
		return Saved{}, err
	}
	return Saved{Kind: "icon", ID: name, Rev: rev, Changed: changed}, nil
}

func (s *Store) SVGIcon(_ context.Context, name string) ([]byte, error) {
	if !slugRe.MatchString(name) {
		return nil, ErrNotFound
	}
	return s.files.ReadFile("icons/" + name + ".svg")
}

func (s *Store) read(kind, id string) ([]byte, error) {
	p, err := docPath(kind, id)
	if err != nil {
		return nil, err
	}
	b, err := s.files.ReadFile(p)
	if errors.Is(err, studio.ErrNotFound) {
		return nil, fmt.Errorf("%w: no %s %q", ErrNotFound, kind, id)
	}
	return b, err
}

// Get is one definition with its data.
func (s *Store) Get(ctx context.Context, kind, id string) (Item, error) {
	b, err := s.read(kind, id)
	if err != nil {
		return Item{}, err
	}
	return s.item(ctx, kind, id, b)
}

func (s *Store) item(ctx context.Context, kind, id string, b []byte) (Item, error) {
	it := Item{Kind: kind, ID: id, Spec: json.RawMessage(bytes.TrimSpace(b)), Data: Data{}}
	var head struct {
		Title   string `json:"title"`
		Program string `json:"program"`
	}
	_ = json.Unmarshal(b, &head)
	it.Title = cmp.Or(head.Title, head.Program, id)
	row, err := s.db.GetWidgetData(ctx, db.GetWidgetDataParams{Kind: kind, ID: id})
	switch {
	case db.IsNotFound(err):
	case err != nil:
		return Item{}, err
	default:
		_ = json.Unmarshal([]byte(row.Data), &it.Data)
		at := row.UpdatedAt.UTC()
		it.UpdatedAt, it.UpdatedBy = &at, row.UpdatedBy
	}
	return it, nil
}

// List is every definition of kind (empty: both), widgets first, by id.
func (s *Store) List(ctx context.Context, kind string) ([]Item, error) {
	kinds := []string{DocWidget, DocWallet}
	if kind != "" {
		if _, err := dir(kind); err != nil {
			return nil, err
		}
		kinds = []string{kind}
	}
	out := []Item{}
	for _, k := range kinds {
		d, _ := dir(k)
		files, err := s.files.ReadDir(d)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(files))
		for name := range files {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			id, ok := strings.CutSuffix(name, ".json")
			if !ok {
				continue
			}
			it, err := s.item(ctx, k, id, files[name])
			if err != nil {
				return nil, err
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// Delete removes a definition and its data.
func (s *Store) Delete(ctx context.Context, kind, id, author string) error {
	p, err := docPath(kind, id)
	if err != nil {
		return err
	}
	s.dataMu.Lock()
	defer s.dataMu.Unlock()
	if _, _, err := s.files.WriteFile(p, nil, author, ""); err != nil {
		if errors.Is(err, studio.ErrNotFound) {
			return fmt.Errorf("%w: no %s %q", ErrNotFound, kind, id)
		}
		return err
	}
	return s.db.DeleteWidgetData(ctx, db.DeleteWidgetDataParams{Kind: kind, ID: id})
}

// SetData replaces the data of a saved definition.
func (s *Store) SetData(ctx context.Context, kind, id string, data json.RawMessage, by string) (Data, error) {
	return s.writeData(ctx, kind, id, by, func(Data) (any, error) {
		var d map[string]any
		if err := json.Unmarshal(data, &d); err != nil || d == nil {
			return nil, fmt.Errorf("%w: data is a JSON object", ErrInvalid)
		}
		return d, nil
	})
}

// PatchData merges patch into the data as a JSON merge patch (RFC 7396):
// null removes a key, objects merge, everything else replaces.
func (s *Store) PatchData(ctx context.Context, kind, id string, patch json.RawMessage, by string) (Data, error) {
	return s.writeData(ctx, kind, id, by, func(cur Data) (any, error) {
		var p map[string]any
		if err := json.Unmarshal(patch, &p); err != nil || p == nil {
			return nil, fmt.Errorf("%w: patch is a JSON object", ErrInvalid)
		}
		return mergePatch(map[string]any(cur), p), nil
	})
}

func (s *Store) writeData(ctx context.Context, kind, id, by string, next func(Data) (any, error)) (Data, error) {
	s.dataMu.Lock()
	defer s.dataMu.Unlock()
	it, err := s.Get(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	v, err := next(it.Data)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	d, err := ParseData(b)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := s.db.PutWidgetData(ctx, db.PutWidgetDataParams{
		Kind: kind, ID: id, Data: string(b), UpdatedBy: cmp.Or(by, "owner"), UpdatedAt: s.now().UTC(),
	}); err != nil {
		return nil, err
	}
	return d, nil
}

func mergePatch(cur, patch map[string]any) map[string]any {
	out := make(map[string]any, len(cur)+len(patch))
	maps.Copy(out, cur)
	for k, v := range patch {
		switch pv := v.(type) {
		case nil:
			delete(out, k)
		case map[string]any:
			old, _ := out[k].(map[string]any)
			out[k] = mergePatch(old, pv)
		default:
			out[k] = v
		}
	}
	return out
}

// Render draws a saved definition with its data as html or png.
func (s *Store) Render(ctx context.Context, kind, id, format string, width int) ([]byte, error) {
	it, err := s.Get(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	return s.RenderSpec(ctx, kind, id, it.Spec, it.Data, format, width)
}

// RenderSpec draws a definition that need not be saved, with sample data.
func (s *Store) RenderSpec(ctx context.Context, kind, id string, spec []byte, data Data, format string, width int) ([]byte, error) {
	doc, err := Parse(kind, id, spec)
	if err != nil {
		return nil, err
	}
	opts := Options{Data: data, AppIcons: s.AppIcons, SVGIcons: s, Width: width}
	switch d := doc.(type) {
	case *Widget:
		if format == "png" {
			return RenderWidgetPNG(ctx, d, opts)
		}
		return RenderWidgetHTML(ctx, d, opts)
	case *Wallet:
		if format == "png" {
			return RenderWalletPNG(ctx, d, opts)
		}
		return RenderWalletHTML(ctx, d, opts)
	}
	return nil, fmt.Errorf("%w: nothing to render", ErrInvalid)
}
