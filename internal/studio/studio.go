// Package studio keeps the owner's scripts in studio.git, an embedded go-git
// repository: every save compiles and lints the TypeScript and commits the
// sources, the bundle, lock.json and meta.json.
package studio

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/vars"
)

const (
	maxFiles     = 32
	maxFileBytes = 128 << 10
	maxTotal     = 512 << 10
	maxNote      = 200
	historyLimit = 50

	bundleFile = "bundle.js"
	lockFile   = "lock.json"
	metaFile   = "meta.json"
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	fileRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+){0,2}\.ts$`)
	iconRe   = regexp.MustCompile(`^svg:[a-z0-9-]{1,40}$`)
	authorRe = regexp.MustCompile(`[<>\x00-\x1f\x7f]+`)

	ErrNotFound = errors.New("studio: not found")
	ErrInvalid  = errors.New("studio: invalid")
)

type Meta struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty" doc:"svg:<name> from icons/ (not served yet)"`
	App         string   `json:"app,omitempty" doc:"package whose icon stands for the script"`
	Needs       []string `json:"needs,omitempty"`
	Timeout     int      `json:"timeout,omitempty" doc:"seconds, at most 900"`
	MaxWait     int      `json:"maxWait,omitempty" doc:"seconds a run waits in the device's queue, at most 3600; default 600"`
	Vars        []string `json:"vars,omitempty" doc:"variables the script reads with vars.get"`
	Secrets     []string `json:"secrets,omitempty" doc:"secrets and logins the script uses with secret() and login.*"`
	Stages      []string `json:"stages,omitempty" doc:"scripts it runs with stage(), read from the code at save"`
}

const (
	maxQueueWait  = 3600
	MaxStageDepth = 3
)

type Studio struct {
	mu   sync.Mutex
	repo *repo
	now  func() time.Time
	dir  string
}

// Open opens or creates the bare repository in dir; with an empty dir the
// repository lives in memory until the server stops.
func Open(dir string, now func() time.Time) (*Studio, error) {
	if now == nil {
		now = time.Now
	}
	r, err := openRepo(dir)
	if err != nil {
		return nil, fmt.Errorf("studio: %w", err)
	}
	return &Studio{repo: r, now: now, dir: dir}, nil
}

// Persistent reports whether scripts survive a restart.
func (s *Studio) Persistent() bool { return s.dir != "" }

// Dir is the repository's folder, empty in memory.
func (s *Studio) Dir() string { return s.dir }

type SaveInput struct {
	Slug   string
	Files  map[string]string
	Note   string
	Author string
	Caps   []string
}

type SaveResult struct {
	Saved       bool         `json:"saved"`
	Unchanged   bool         `json:"unchanged,omitempty"`
	Slug        string       `json:"slug"`
	Rev         string       `json:"rev,omitempty"`
	Meta        *Meta        `json:"meta,omitempty"`
	Lock        lock         `json:"lock,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

type lock map[string]string

// Save merges files into the script's current sources (an empty source
// deletes a file), compiles and lints them and commits when nothing is an
// error. Diagnostics come back either way.
func (s *Studio) Save(in SaveInput) (SaveResult, error) {
	res := SaveResult{Slug: in.Slug, Diagnostics: []Diagnostic{}}
	if !slugRe.MatchString(in.Slug) {
		return res, fmt.Errorf("%w: slug %q: lowercase letters, digits and dashes, up to 48", ErrInvalid, in.Slug)
	}
	note := strings.TrimSpace(in.Note)
	if note == "" || utf8.RuneCountInString(note) > maxNote {
		return res, fmt.Errorf("%w: note: what changed and why, 1 to %d characters (the commit message)", ErrInvalid, maxNote)
	}
	if len(in.Files) == 0 {
		return res, fmt.Errorf("%w: files: {\"main.ts\": source, …}", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	head, err := s.repo.resolve("")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return res, err
	}
	files, err := s.sources(head, in.Slug)
	if err != nil {
		return res, err
	}
	for name, src := range in.Files {
		if !fileRe.MatchString(name) {
			return res, fmt.Errorf("%w: file %q: a .ts path inside the script, up to 3 levels", ErrInvalid, name)
		}
		if src == "" {
			delete(files, name)
			continue
		}
		files[name] = src
	}
	total := 0
	for name, src := range files {
		if len(src) > maxFileBytes {
			return res, fmt.Errorf("%w: %s has %d bytes, more than %d", ErrInvalid, name, len(src), maxFileBytes)
		}
		total += len(src)
	}
	switch {
	case len(files) > maxFiles:
		return res, fmt.Errorf("%w: %d files, at most %d", ErrInvalid, len(files), maxFiles)
	case total > maxTotal:
		return res, fmt.Errorf("%w: %d bytes of sources, at most %d", ErrInvalid, total, maxTotal)
	case files[entry] == "":
		return res, fmt.Errorf("%w: a script needs main.ts", ErrInvalid)
	}

	var meta map[string]any
	var stages []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		l := lint(name, files[name])
		stages = append(stages, l.stages...)
		res.Diagnostics = append(res.Diagnostics, l.diags...)
		res.Diagnostics = append(res.Diagnostics, commentRatio(name, files[name])...)
		if name == entry {
			meta = l.meta
		}
	}
	m, metaDiags := checkMeta(meta, in.Caps)
	res.Diagnostics = append(res.Diagnostics, metaDiags...)
	b, diags := compile(in.Slug, files, func(slug string) (map[string]string, string, error) {
		return s.library(head, slug)
	})
	res.Diagnostics = append(res.Diagnostics, diags...)
	if !hasErrors(res.Diagnostics) {
		for lib := range b.lock {
			stages = append(stages, s.meta(head, lib).Stages...)
		}
		slices.Sort(stages)
		m.Stages = slices.Compact(stages)
		res.Diagnostics = append(res.Diagnostics, s.checkStages(head, in.Slug, m.Stages)...)
	}
	if hasErrors(res.Diagnostics) {
		return res, nil
	}

	out := map[string][]byte{bundleFile: []byte(b.js)}
	for name, src := range files {
		out[name] = []byte(src)
	}
	out[lockFile], _ = json.MarshalIndent(b.lock, "", "  ")
	out[metaFile], _ = json.MarshalIndent(m, "", "  ")
	author := cmp.Or(strings.Join(strings.Fields(authorRe.ReplaceAllString(in.Author, " ")), " "), "owner")
	h, changed, err := s.repo.commit("scripts/"+in.Slug, out, author, note, s.now())
	if err != nil {
		return res, err
	}
	res.Saved, res.Unchanged, res.Rev, res.Meta, res.Lock = true, !changed, h.String(), &m, b.lock
	return res, nil
}

func checkMeta(raw map[string]any, caps []string) (Meta, []Diagnostic) {
	var m Meta
	if raw == nil {
		return m, nil
	}
	var ds []Diagnostic
	bad := func(format string, args ...any) {
		ds = append(ds, Diagnostic{Level: LevelError, File: entry, Rule: "meta", Message: fmt.Sprintf(format, args...)})
	}
	str := func(key string, limit int) string {
		v, ok := raw[key]
		if !ok {
			return ""
		}
		s, ok := v.(string)
		if !ok {
			bad("meta.%s must be a string literal", key)
			return ""
		}
		if utf8.RuneCountInString(s) > limit {
			bad("meta.%s has more than %d characters", key, limit)
		}
		return s
	}
	m.Name = strings.TrimSpace(str("name", 80))
	m.Description = str("description", 500)
	m.Icon = str("icon", 44)
	m.App = str("app", 200)
	if m.Name == "" {
		bad("meta.name is required: what the owner sees on the script's card")
	}
	if m.Icon != "" && !iconRe.MatchString(m.Icon) {
		bad("meta.icon is svg:<name> (lowercase letters, digits, dashes)")
	}
	if v, ok := raw["timeout"]; ok {
		f, ok := v.(float64)
		if !ok || f < 1 || f > scripthost.MaxTimeout.Seconds() {
			bad("meta.timeout is seconds, 1 to %d", int(scripthost.MaxTimeout.Seconds()))
		} else {
			m.Timeout = int(f)
		}
	}
	if v, ok := raw["maxWait"]; ok {
		f, ok := v.(float64)
		if !ok || f < 1 || f > maxQueueWait {
			bad("meta.maxWait is seconds, 1 to %d", maxQueueWait)
		} else {
			m.MaxWait = int(f)
		}
	}
	if v, ok := raw["needs"]; ok {
		list, ok := v.([]any)
		if !ok {
			bad("meta.needs is a list of capabilities")
		}
		for _, item := range list {
			c, _ := item.(string)
			switch {
			case !slices.Contains(scriptNeeds, c):
				bad("meta.needs: unknown capability %v; scripts use %s", item, strings.Join(scriptNeeds, ", "))
			case caps != nil && !slices.Contains(caps, c):
				bad("meta.needs: %s is wider than this token's capabilities", c)
			default:
				m.Needs = append(m.Needs, c)
			}
		}
	}
	m.Vars = names(raw, "vars", bad)
	m.Secrets = names(raw, "secrets", bad)
	return m, ds
}

var scriptNeeds = []string{"screen", "input", "traffic", "web", "web.eval", "ai", "agent"}

func names(raw map[string]any, key string, bad func(string, ...any)) []string {
	v, ok := raw[key]
	if !ok {
		return nil
	}
	list, ok := v.([]any)
	if !ok || len(list) > 32 {
		bad("meta.%s is a list of up to 32 names", key)
		return nil
	}
	var out []string
	for _, item := range list {
		n, _ := item.(string)
		if !vars.ValidName(n) {
			bad("meta.%s: %v is not a name (A–Z, 0–9 and _, starts with a letter)", key, item)
			continue
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func (s *Studio) sources(c *object.Commit, slug string) (map[string]string, error) {
	out := map[string]string{}
	if c == nil {
		return out, nil
	}
	hashes, err := s.repo.files(c, "scripts/"+slug)
	if err != nil {
		return nil, err
	}
	for name, h := range hashes {
		if path.Ext(name) != ".ts" {
			continue
		}
		data, err := s.repo.read(h)
		if err != nil {
			return nil, err
		}
		out[name] = string(data)
	}
	return out, nil
}

func (s *Studio) library(head *object.Commit, slug string) (map[string]string, string, error) {
	files, err := s.sources(head, slug)
	if err != nil {
		return nil, "", err
	}
	if len(files) == 0 {
		return nil, "", fmt.Errorf("no script %s to import", slug)
	}
	hash, err := s.repo.treeHash(head, "scripts/"+slug)
	return files, hash, err
}

func (s *Studio) meta(c *object.Commit, slug string) Meta {
	var m Meta
	if c == nil {
		return m
	}
	hashes, err := s.repo.files(c, "scripts/"+slug)
	if err != nil {
		return m
	}
	if h, ok := hashes[metaFile]; ok {
		if data, err := s.repo.read(h); err == nil {
			_ = json.Unmarshal(data, &m)
		}
	}
	return m
}

// checkStages refuses stage() of a missing script, a cycle back to slug and
// nesting deeper than MaxStageDepth.
func (s *Studio) checkStages(head *object.Commit, slug string, stages []string) []Diagnostic {
	var ds []Diagnostic
	bad := func(format string, args ...any) {
		ds = append(ds, Diagnostic{Level: LevelError, File: entry, Rule: "stage", Message: fmt.Sprintf(format, args...)})
	}
	var depth func(at string, path []string) int
	depth = func(at string, path []string) int {
		if len(path) > MaxStageDepth+1 {
			return len(path)
		}
		deepest := 0
		for _, next := range s.meta(head, at).Stages {
			if next == slug || slices.Contains(path, next) {
				bad("stage cycle: %s → %s", strings.Join(append(path, at), " → "), next)
				continue
			}
			deepest = max(deepest, 1+depth(next, append(slices.Clone(path), at)))
		}
		return deepest
	}
	for _, target := range stages {
		if target == slug {
			bad("stage(%q): a script cannot run itself", target)
			continue
		}
		if s.meta(head, target).Name == "" {
			bad("stage(%q): no such script; save it first", target)
			continue
		}
		if d := 1 + depth(target, []string{slug}); d > MaxStageDepth {
			bad("stage(%q) nests %d levels deep, at most %d", target, d, MaxStageDepth)
		}
	}
	return ds
}

// Changed says whether slug or a script it stages differs at HEAD from rev:
// a schedule approved at rev needs a new approval then.
func (s *Studio) Changed(slug, rev string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	then, err := s.repo.resolve(rev)
	if err != nil {
		return true, err
	}
	now, err := s.repo.resolve("")
	if err != nil {
		return true, err
	}
	if then.Hash == now.Hash {
		return false, nil
	}
	seen := map[string]bool{}
	queue := []string{slug}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if seen[at] {
			continue
		}
		seen[at] = true
		a, errA := s.repo.treeHash(then, "scripts/"+at)
		b, errB := s.repo.treeHash(now, "scripts/"+at)
		if errA != nil || errB != nil || a != b {
			return true, nil
		}
		queue = append(queue, s.meta(then, at).Stages...)
	}
	return false, nil
}

type Script struct {
	Slug  string            `json:"slug"`
	Rev   string            `json:"rev"`
	Meta  Meta              `json:"meta"`
	Files map[string]string `json:"files,omitempty"`
	Lock  map[string]string `json:"lock,omitempty"`
}

// Get reads a script at a revision (a commit hash or prefix; empty is HEAD).
func (s *Studio) Get(slug, rev string) (Script, error) {
	sc, _, err := s.get(slug, rev, true)
	return sc, err
}

// Bundle is what a run executes: the compiled script at a revision.
func (s *Studio) Bundle(slug, rev string) (Script, string, error) {
	return s.get(slug, rev, false)
}

func (s *Studio) get(slug, rev string, withSources bool) (Script, string, error) {
	if !slugRe.MatchString(slug) {
		return Script{}, "", fmt.Errorf("%w: no script %q", ErrNotFound, slug)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.repo.resolve(rev)
	if err != nil {
		return Script{}, "", err
	}
	hashes, err := s.repo.files(c, "scripts/"+slug)
	if err != nil {
		return Script{}, "", err
	}
	if len(hashes) == 0 {
		return Script{}, "", fmt.Errorf("%w: no script %q at %s", ErrNotFound, slug, short(c.Hash.String()))
	}
	sc := Script{Slug: slug, Rev: c.Hash.String()}
	var bundle string
	for name, h := range hashes {
		isSource := path.Ext(name) == ".ts"
		if isSource && !withSources {
			continue
		}
		data, err := s.repo.read(h)
		if err != nil {
			return Script{}, "", err
		}
		switch {
		case isSource:
			if sc.Files == nil {
				sc.Files = map[string]string{}
			}
			sc.Files[name] = string(data)
		case name == metaFile:
			_ = json.Unmarshal(data, &sc.Meta)
		case name == lockFile:
			_ = json.Unmarshal(data, &sc.Lock)
		case name == bundleFile:
			bundle = string(data)
		}
	}
	return sc, bundle, nil
}

// List is every script at HEAD whose slug, name or description contains find.
func (s *Studio) List(find string) ([]Script, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.repo.resolve("")
	if errors.Is(err, ErrNotFound) {
		return []Script{}, nil
	}
	if err != nil {
		return nil, err
	}
	hashes, err := s.repo.files(c, "scripts")
	if err != nil {
		return nil, err
	}
	find = strings.ToLower(strings.TrimSpace(find))
	out := []Script{}
	for name, h := range hashes {
		slug, file, ok := strings.Cut(name, "/")
		if !ok || file != metaFile {
			continue
		}
		data, err := s.repo.read(h)
		if err != nil {
			return nil, err
		}
		sc := Script{Slug: slug, Rev: c.Hash.String()}
		_ = json.Unmarshal(data, &sc.Meta)
		hay := strings.ToLower(slug + " " + sc.Meta.Name + " " + sc.Meta.Description)
		if strings.Contains(hay, find) {
			out = append(out, sc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

type Commit struct {
	Rev     string    `json:"rev"`
	Author  string    `json:"author"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// History lists the newest commits that touched path (a file or folder of
// studio.git, e.g. scripts/<slug>; empty is everything).
func (s *Studio) History(p string) ([]Commit, error) {
	p = strings.Trim(path.Clean("/"+strings.TrimSpace(p)), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	commits, err := s.repo.log(p, historyLimit)
	if err != nil {
		return nil, err
	}
	out := make([]Commit, 0, len(commits))
	for _, c := range commits {
		out = append(out, Commit{Rev: c.Hash.String(), Author: c.Author.Name, Message: strings.TrimSpace(c.Message), At: c.Author.When.UTC()})
	}
	return out, nil
}

// Types is molo.d.ts for agents that check their scripts locally.
func Types() string { return scripthost.DTS() }

func short(rev string) string { return rev[:min(len(rev), 12)] }
