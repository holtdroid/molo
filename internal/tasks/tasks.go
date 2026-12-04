// Package tasks keeps the agents' persistent tasks: goal and status, notes,
// observations (saved molo_look answers) and links to scripts, with
// retention.
package tasks

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
)

const (
	MaxTitle         = 80
	MaxGoal          = 2 << 10
	MaxNote          = 2 << 10
	MaxObservation   = 64 << 10
	MaxImage         = 4 << 20
	MaxObservations  = 200
	MaxTaskBytes     = 20 << 20
	ObservationTTL   = 30 * 24 * time.Hour
	DeletedNoteTTL   = 7 * 24 * time.Hour
	StatusOpen       = "open"
	StatusPaused     = "paused"
	StatusDone       = "done"
	ClearNotes       = "notes"
	ClearObservation = "observations"
	ClearAll         = "all"
)

var (
	ErrNotFound = errors.New("tasks: not found")
	ErrInvalid  = errors.New("tasks: invalid")
)

var (
	idPattern    = regexp.MustCompile(`^t_[0-9a-f]{12}$`)
	labelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,63}$`)
	refPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	linkKinds    = []string{"script", "widget", "wallet", "var"}
	statuses     = []string{StatusOpen, StatusPaused, StatusDone}
)

// IsID reports whether s looks like a task id t_….
func IsID(s string) bool { return idPattern.MatchString(s) }

type Task struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Goal         string    `json:"goal"`
	Status       string    `json:"status" enum:"open,paused,done"`
	CreatedBy    string    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Notes        int       `json:"notes"`
	Observations int       `json:"observations"`
	Pinned       *Note     `json:"pinned,omitempty"`
	Links        []Link    `json:"links"`
}

type Link struct {
	Kind string `json:"kind" enum:"script,widget,wallet,var"`
	Ref  string `json:"ref"`
}

type Note struct {
	ID        string     `json:"id"`
	Author    string     `json:"author"`
	Text      string     `json:"text"`
	Pinned    bool       `json:"pinned"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	DeletedAt *time.Time `json:"deletedAt,omitempty"`
}

type Observation struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Device    string    `json:"device,omitempty"`
	Action    string    `json:"action"`
	Author    string    `json:"author"`
	Image     bool      `json:"image"`
	Bytes     int64     `json:"bytes"`
	CreatedAt time.Time `json:"createdAt"`
	Text      string    `json:"text,omitempty"`
}

type Store struct {
	db   *db.DB
	now  func() time.Time
	mask func(string) string
}

// New stores tasks in d; mask (the secrets masker) runs over every text
// before it is written.
func New(d *db.DB, now func() time.Time, mask func(string) string) *Store {
	if now == nil {
		now = time.Now
	}
	if mask == nil {
		mask = func(s string) string { return s }
	}
	return &Store{db: d, now: now, mask: mask}
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func clean(s string) string { return strings.TrimSpace(strings.ToValidUTF8(s, "")) }

func checkTitle(title string) (string, error) {
	title = strings.Join(strings.Fields(clean(title)), " ")
	if title == "" || utf8.RuneCountInString(title) > MaxTitle {
		return "", invalid("title has 1 to %d characters", MaxTitle)
	}
	return title, nil
}

func checkGoal(goal string) (string, error) {
	goal = clean(goal)
	if len(goal) > MaxGoal {
		return "", invalid("goal is at most %d bytes", MaxGoal)
	}
	return goal, nil
}

func (s *Store) at() time.Time { return s.now().UTC() }

type CreateInput struct {
	Title string
	Goal  string
	By    string
}

func (s *Store) Create(ctx context.Context, in CreateInput) (Task, error) {
	title, err := checkTitle(in.Title)
	if err != nil {
		return Task{}, err
	}
	goal, err := checkGoal(in.Goal)
	if err != nil {
		return Task{}, err
	}
	now := s.at()
	id := newID("t_")
	if err := s.db.CreateTask(ctx, db.CreateTaskParams{
		ID: id, Title: s.mask(title), Goal: s.mask(goal), CreatedBy: cmp.Or(in.By, "owner"), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return Task{}, err
	}
	return s.Get(ctx, id)
}

func (s *Store) row(ctx context.Context, id string) (db.Task, error) {
	row, err := s.db.GetTask(ctx, strings.TrimSpace(id))
	if db.IsNotFound(err) {
		return row, fmt.Errorf("%w: no task %q; molo_studio task.list shows them", ErrNotFound, id)
	}
	return row, err
}

func (s *Store) Get(ctx context.Context, id string) (Task, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return Task{}, err
	}
	return s.fill(ctx, row)
}

func (s *Store) fill(ctx context.Context, row db.Task) (Task, error) {
	t := Task{
		ID: row.ID, Title: s.mask(row.Title), Goal: s.mask(row.Goal), Status: row.Status, CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC(), Links: []Link{},
	}
	notes, err := s.db.CountTaskNotes(ctx, row.ID)
	if err != nil {
		return t, err
	}
	obs, err := s.db.CountTaskObservations(ctx, row.ID)
	if err != nil {
		return t, err
	}
	t.Notes, t.Observations = int(notes), int(obs)
	list, err := s.Notes(ctx, row.ID, false)
	if err != nil {
		return t, err
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Pinned {
			t.Pinned = &list[i]
			break
		}
	}
	links, err := s.db.ListTaskLinks(ctx, row.ID)
	if err != nil {
		return t, err
	}
	for _, l := range links {
		t.Links = append(t.Links, Link{Kind: l.Kind, Ref: l.Ref})
	}
	return t, nil
}

// List is the tasks with status, newest change first; empty status is open
// and paused, "all" is every task.
func (s *Store) List(ctx context.Context, status string) ([]Task, error) {
	status = strings.TrimSpace(status)
	if status != "" && status != "all" && !slices.Contains(statuses, status) {
		return nil, invalid("status is open, paused, done or all")
	}
	if err := s.Prune(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.ListTasks(ctx)
	if err != nil {
		return nil, err
	}
	out := []Task{}
	for _, row := range rows {
		switch {
		case status == "all":
		case status == "" && row.Status == StatusDone:
			continue
		case status != "" && row.Status != status:
			continue
		}
		t, err := s.fill(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

type UpdateInput struct {
	Title  *string
	Goal   *string
	Status *string
}

func (s *Store) Update(ctx context.Context, id string, in UpdateInput) (Task, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if in.Title != nil {
		if row.Title, err = checkTitle(*in.Title); err != nil {
			return Task{}, err
		}
		row.Title = s.mask(row.Title)
	}
	if in.Goal != nil {
		if row.Goal, err = checkGoal(*in.Goal); err != nil {
			return Task{}, err
		}
		row.Goal = s.mask(row.Goal)
	}
	if in.Status != nil {
		if !slices.Contains(statuses, *in.Status) {
			return Task{}, invalid("status is open, paused or done")
		}
		row.Status = *in.Status
	}
	if _, err := s.db.UpdateTask(ctx, db.UpdateTaskParams{
		Title: row.Title, Goal: row.Goal, Status: row.Status, UpdatedAt: s.at(), ID: row.ID,
	}); err != nil {
		return Task{}, err
	}
	return s.Get(ctx, row.ID)
}

func (s *Store) Delete(ctx context.Context, id string) error {
	n, err := s.db.DeleteTask(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: no task %q", ErrNotFound, id)
	}
	return nil
}

func (s *Store) touch(ctx context.Context, id string) error {
	return s.db.TouchTask(ctx, db.TouchTaskParams{UpdatedAt: s.at(), ID: id})
}

func checkLink(l Link) (Link, error) {
	l.Kind, l.Ref = cmp.Or(strings.TrimSpace(l.Kind), "script"), strings.TrimSpace(l.Ref)
	if !slices.Contains(linkKinds, l.Kind) {
		return l, invalid("link kind is script, widget, wallet or var")
	}
	if !refPattern.MatchString(l.Ref) {
		return l, invalid("link ref is a slug, id or variable name of up to 64 characters")
	}
	return l, nil
}

func (s *Store) Link(ctx context.Context, id string, l Link) (Task, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if l, err = checkLink(l); err != nil {
		return Task{}, err
	}
	if err := s.db.PutTaskLink(ctx, db.PutTaskLinkParams{TaskID: row.ID, Kind: l.Kind, Ref: l.Ref, CreatedAt: s.at()}); err != nil {
		return Task{}, err
	}
	if err := s.touch(ctx, row.ID); err != nil {
		return Task{}, err
	}
	return s.Get(ctx, row.ID)
}

func (s *Store) Unlink(ctx context.Context, id string, l Link) (Task, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if l, err = checkLink(l); err != nil {
		return Task{}, err
	}
	n, err := s.db.DeleteTaskLink(ctx, db.DeleteTaskLinkParams{TaskID: row.ID, Kind: l.Kind, Ref: l.Ref})
	if err != nil {
		return Task{}, err
	}
	if n == 0 {
		return Task{}, fmt.Errorf("%w: the task has no %s link %q", ErrNotFound, l.Kind, l.Ref)
	}
	return s.Get(ctx, row.ID)
}

type NoteInput struct {
	Task   string
	ID     string
	Text   string
	Pin    *bool
	Author string
}

// Note adds a note, or with ID edits one (and brings back a cleared one).
func (s *Store) Note(ctx context.Context, in NoteInput) (Note, error) {
	row, err := s.row(ctx, in.Task)
	if err != nil {
		return Note{}, err
	}
	text := clean(in.Text)
	if len(text) > MaxNote {
		return Note{}, invalid("a note is at most %d bytes", MaxNote)
	}
	now := s.at()
	if in.ID == "" {
		if text == "" {
			return Note{}, invalid("a note needs text")
		}
		id := newID("n_")
		if err := s.db.CreateTaskNote(ctx, db.CreateTaskNoteParams{
			ID: id, TaskID: row.ID, Author: cmp.Or(in.Author, "owner"), Text: s.mask(text), Pinned: in.Pin != nil && *in.Pin,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return Note{}, err
		}
		in.ID = id
	} else {
		n, err := s.note(ctx, row.ID, in.ID)
		if err != nil {
			return Note{}, err
		}
		if text == "" {
			text = n.Text
		}
		pinned := n.Pinned
		if in.Pin != nil {
			pinned = *in.Pin
		}
		if err := s.db.UpdateTaskNote(ctx, db.UpdateTaskNoteParams{Text: s.mask(text), Pinned: pinned, UpdatedAt: now, ID: n.ID}); err != nil {
			return Note{}, err
		}
	}
	if err := s.touch(ctx, row.ID); err != nil {
		return Note{}, err
	}
	return s.note(ctx, row.ID, in.ID)
}

func (s *Store) note(ctx context.Context, task, id string) (Note, error) {
	n, err := s.db.GetTaskNote(ctx, db.GetTaskNoteParams{ID: strings.TrimSpace(id), TaskID: task})
	if db.IsNotFound(err) {
		return Note{}, fmt.Errorf("%w: the task has no note %q", ErrNotFound, id)
	}
	if err != nil {
		return Note{}, err
	}
	return s.noteOf(n), nil
}

func (s *Store) noteOf(n db.TaskNote) Note {
	out := Note{ID: n.ID, Author: n.Author, Text: s.mask(n.Text), Pinned: n.Pinned, CreatedAt: n.CreatedAt.UTC(), UpdatedAt: n.UpdatedAt.UTC()}
	if n.DeletedAt != nil {
		d := n.DeletedAt.UTC()
		out.DeletedAt = &d
	}
	return out
}

// Notes is the task's notes, oldest first; deleted adds the cleared ones
// still kept for DeletedNoteTTL.
func (s *Store) Notes(ctx context.Context, task string, deleted bool) ([]Note, error) {
	rows, err := s.db.ListTaskNotes(ctx, task)
	if err != nil {
		return nil, err
	}
	out := []Note{}
	for _, r := range rows {
		if r.DeletedAt != nil && !deleted {
			continue
		}
		out = append(out, s.noteOf(r))
	}
	return out, nil
}

type ClearInput struct {
	Task   string
	What   string
	Before time.Time
	Note   string
}

type Cleared struct {
	Notes        int `json:"notes"`
	Observations int `json:"observations"`
}

// Clear deletes one note, or the notes (pinned ones stay) and/or the
// observations made before Before (zero is now). Notes are deleted softly.
func (s *Store) Clear(ctx context.Context, in ClearInput) (Cleared, error) {
	row, err := s.row(ctx, in.Task)
	if err != nil {
		return Cleared{}, err
	}
	now := s.at()
	var out Cleared
	if in.Note != "" {
		n, err := s.db.SoftDeleteTaskNote(ctx, db.SoftDeleteTaskNoteParams{DeletedAt: &now, ID: strings.TrimSpace(in.Note), TaskID: row.ID})
		if err != nil {
			return out, err
		}
		if n == 0 {
			return out, fmt.Errorf("%w: the task has no note %q", ErrNotFound, in.Note)
		}
		out.Notes = 1
		return out, s.touch(ctx, row.ID)
	}
	what := strings.TrimSpace(in.What)
	if what != ClearNotes && what != ClearObservation && what != ClearAll {
		return out, invalid("what is notes, observations or all")
	}
	before := in.Before
	if before.IsZero() {
		before = now.Add(time.Second)
	}
	if what != ClearObservation {
		n, err := s.db.SoftDeleteTaskNotes(ctx, db.SoftDeleteTaskNotesParams{Now: &now, TaskID: row.ID, Before: before})
		if err != nil {
			return out, err
		}
		out.Notes = int(n)
	}
	if what != ClearNotes {
		n, err := s.db.DeleteTaskObservations(ctx, db.DeleteTaskObservationsParams{TaskID: row.ID, CreatedAt: before})
		if err != nil {
			return out, err
		}
		out.Observations = int(n)
	}
	return out, s.touch(ctx, row.ID)
}

type KeepInput struct {
	Task   string
	Label  string
	Device string
	Action string
	Author string
	Text   string
	Image  []byte
	MIME   string
}

// Keep saves an observation, masked, and trims the task to its retention.
func (s *Store) Keep(ctx context.Context, in KeepInput) (Observation, error) {
	row, err := s.row(ctx, in.Task)
	if err != nil {
		return Observation{}, err
	}
	label := strings.TrimSpace(in.Label)
	if !labelPattern.MatchString(label) {
		return Observation{}, invalid("keep is a label of 1 to 64 letters, digits, spaces and . _ : -")
	}
	text := s.mask(strings.ToValidUTF8(in.Text, ""))
	if len(text) > MaxObservation {
		text = text[:MaxObservation]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	if len(in.Image) > MaxImage {
		return Observation{}, invalid("the image is larger than %d MiB", MaxImage>>20)
	}
	mime := ""
	if len(in.Image) > 0 {
		mime = cmp.Or(in.MIME, "image/jpeg")
		if mime != "image/jpeg" && mime != "image/png" {
			return Observation{}, invalid("the image is a JPEG or a PNG, not %s", mime)
		}
	}
	o := Observation{
		ID: newID("o_"), Label: label, Device: in.Device, Action: in.Action, Author: cmp.Or(in.Author, "owner"),
		Image: len(in.Image) > 0, Bytes: int64(len(text) + len(in.Image)), CreatedAt: s.at(), Text: text,
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if err := q.CreateTaskObservation(ctx, db.CreateTaskObservationParams{
			ID: o.ID, TaskID: row.ID, Label: o.Label, DeviceID: o.Device, Action: o.Action, Author: o.Author, Text: o.Text,
			Image: in.Image, ImageMime: mime, Bytes: o.Bytes, CreatedAt: o.CreatedAt,
		}); err != nil {
			return err
		}
		return q.TouchTask(ctx, db.TouchTaskParams{UpdatedAt: o.CreatedAt, ID: row.ID})
	})
	if err != nil {
		return Observation{}, err
	}
	if err := s.trim(ctx, row.ID); err != nil {
		return Observation{}, err
	}
	return o, nil
}

func (s *Store) trim(ctx context.Context, task string) error {
	if err := s.Prune(ctx); err != nil {
		return err
	}
	rows, err := s.db.ListTaskObservations(ctx, task)
	if err != nil {
		return err
	}
	var total int64
	for i, r := range rows {
		total += r.Bytes
		if i < MaxObservations && total <= MaxTaskBytes {
			continue
		}
		if _, err := s.db.DeleteTaskObservation(ctx, db.DeleteTaskObservationParams{ID: r.ID, TaskID: task}); err != nil {
			return err
		}
	}
	return nil
}

// Prune drops observations older than ObservationTTL and notes cleared more
// than DeletedNoteTTL ago.
func (s *Store) Prune(ctx context.Context) error {
	now := s.at()
	if err := s.db.PruneTaskObservations(ctx, now.Add(-ObservationTTL)); err != nil {
		return err
	}
	cut := now.Add(-DeletedNoteTTL)
	return s.db.PurgeTaskNotes(ctx, &cut)
}

type ObservationsInput struct {
	Task  string
	Label string
	Since time.Time
	Limit int
}

// Observations lists observations newest first, without their text.
func (s *Store) Observations(ctx context.Context, in ObservationsInput) ([]Observation, error) {
	row, err := s.row(ctx, in.Task)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.ListTaskObservations(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	out := []Observation{}
	for _, r := range rows {
		if in.Label != "" && r.Label != in.Label {
			continue
		}
		if !in.Since.IsZero() && r.CreatedAt.Before(in.Since) {
			continue
		}
		out = append(out, Observation{
			ID: r.ID, Label: r.Label, Device: r.DeviceID, Action: r.Action, Author: r.Author, Image: r.ImageMime != "",
			Bytes: r.Bytes, CreatedAt: r.CreatedAt.UTC(),
		})
		if in.Limit > 0 && len(out) == in.Limit {
			break
		}
	}
	return out, nil
}

// Observation is one observation with its text; ref is its id or a label,
// which means the newest observation with that label.
func (s *Store) Observation(ctx context.Context, task, ref string) (Observation, error) {
	ref = strings.TrimSpace(ref)
	id := ref
	if !strings.HasPrefix(ref, "o_") {
		latest, err := s.db.LatestTaskObservation(ctx, db.LatestTaskObservationParams{TaskID: task, Label: ref})
		if db.IsNotFound(err) {
			return Observation{}, fmt.Errorf("%w: the task has no observation %q", ErrNotFound, ref)
		}
		if err != nil {
			return Observation{}, err
		}
		id = latest
	}
	r, err := s.db.GetTaskObservation(ctx, db.GetTaskObservationParams{ID: id, TaskID: task})
	if db.IsNotFound(err) {
		return Observation{}, fmt.Errorf("%w: the task has no observation %q", ErrNotFound, ref)
	}
	if err != nil {
		return Observation{}, err
	}
	return Observation{
		ID: r.ID, Label: r.Label, Device: r.DeviceID, Action: r.Action, Author: r.Author, Image: r.ImageMime != "",
		Bytes: r.Bytes, CreatedAt: r.CreatedAt.UTC(), Text: s.mask(r.Text),
	}, nil
}

func (s *Store) Image(ctx context.Context, task, id string) ([]byte, string, error) {
	r, err := s.db.GetTaskObservationImage(ctx, db.GetTaskObservationImageParams{ID: id, TaskID: task})
	if db.IsNotFound(err) || (err == nil && len(r.Image) == 0) {
		return nil, "", fmt.Errorf("%w: no image for observation %q", ErrNotFound, id)
	}
	return r.Image, r.ImageMime, err
}

func (s *Store) DeleteObservation(ctx context.Context, task, id string) error {
	n, err := s.db.DeleteTaskObservation(ctx, db.DeleteTaskObservationParams{ID: id, TaskID: task})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: the task has no observation %q", ErrNotFound, id)
	}
	return nil
}
