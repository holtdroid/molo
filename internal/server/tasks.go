package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/tasks"
)

const taskRunsPerScript = 5

// ScriptRuns is what the Tasks page, card actions and owner questions need
// of internal/runs.
type ScriptRuns interface {
	List(ctx context.Context, slug string, limit int) ([]runs.Run, error)
	Start(ctx context.Context, in runs.StartInput) (runs.Run, error)
	Prompts() []runs.Prompt
	Answer(id string, a runs.Answer) error
}

type TaskDetail struct {
	Task         tasks.Task          `json:"task"`
	Notes        []tasks.Note        `json:"notes"`
	Cleared      []tasks.Note        `json:"cleared" doc:"notes cleared in the last 7 days; PATCH brings one back"`
	Observations []tasks.Observation `json:"observations" doc:"newest first, without text"`
	Runs         []runs.Run          `json:"runs" doc:"the latest runs of the linked scripts, newest first, without logs"`
}

type CreateTaskInput struct {
	Title string `json:"title" minLength:"1" maxLength:"80"`
	Goal  string `json:"goal,omitempty" maxLength:"2048"`
}

type UpdateTaskInput struct {
	Title  *string `json:"title,omitempty" maxLength:"80"`
	Goal   *string `json:"goal,omitempty" maxLength:"2048"`
	Status *string `json:"status,omitempty" enum:"open,paused,done"`
}

type NoteInput struct {
	Text   string `json:"text,omitempty" maxLength:"2048" doc:"empty keeps the text when editing"`
	Pinned *bool  `json:"pinned,omitempty"`
}

type taskRef struct {
	ID string `path:"id"`
}

type noteRef struct {
	ID   string `path:"id"`
	Note string `path:"note"`
}

type observationRef struct {
	ID          string `path:"id"`
	Observation string `path:"observation"`
}

func (s *Server) registerTasks(api huma.API, mux *http.ServeMux) {
	tags := []string{"tasks"}

	huma.Register(api, huma.Operation{
		OperationID: "listTasks", Method: http.MethodGet, Path: "/api/v1/tasks", Tags: tags, Security: signedIn,
		Summary: "Agents' tasks, newest change first",
	},
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"open,paused,done,all" doc:"empty: open and paused"`
		},
		) (*struct{ Body []tasks.Task }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			list, err := t.List(ctx, in.Status)
			return &struct{ Body []tasks.Task }{list}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "createTask", Method: http.MethodPost, Path: "/api/v1/tasks", Tags: tags, Security: signedIn,
		Summary: "Start a task", DefaultStatus: http.StatusCreated,
	},
		func(ctx context.Context, in *struct{ Body CreateTaskInput }) (*struct{ Body tasks.Task }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			task, err := t.Create(ctx, tasks.CreateInput{Title: in.Body.Title, Goal: in.Body.Goal, By: "owner"})
			return &struct{ Body tasks.Task }{task}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "getTask", Method: http.MethodGet, Path: "/api/v1/tasks/{id}", Tags: tags, Security: signedIn,
		Summary: "A task with its notes, observations and the runs of its scripts",
	},
		func(ctx context.Context, in *taskRef) (*struct{ Body TaskDetail }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			d, err := s.taskDetail(ctx, t, in.ID)
			return &struct{ Body TaskDetail }{d}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "updateTask", Method: http.MethodPatch, Path: "/api/v1/tasks/{id}", Tags: tags, Security: signedIn,
		Summary: "Rename a task, change its goal or status",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body UpdateTaskInput
		},
		) (*struct{ Body tasks.Task }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			task, err := t.Update(ctx, in.ID, tasks.UpdateInput{Title: in.Body.Title, Goal: in.Body.Goal, Status: in.Body.Status})
			return &struct{ Body tasks.Task }{task}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteTask", Method: http.MethodDelete, Path: "/api/v1/tasks/{id}", Tags: tags, Security: signedIn,
		Summary: "Delete a task with its notes and observations", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *taskRef) (*struct{}, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			if err := t.Delete(ctx, in.ID); err != nil {
				return nil, taskError(err)
			}
			s.opts.Logger.Info("task deleted", "task", in.ID)
			return nil, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "addTaskNote", Method: http.MethodPost, Path: "/api/v1/tasks/{id}/notes", Tags: tags, Security: signedIn,
		Summary: "Add a note as the owner", DefaultStatus: http.StatusCreated,
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body NoteInput
		},
		) (*struct{ Body tasks.Note }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			n, err := t.Note(ctx, tasks.NoteInput{Task: in.ID, Text: in.Body.Text, Pin: in.Body.Pinned, Author: "owner"})
			return &struct{ Body tasks.Note }{n}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "updateTaskNote", Method: http.MethodPatch, Path: "/api/v1/tasks/{id}/notes/{note}", Tags: tags, Security: signedIn,
		Summary: "Edit, pin or unpin a note; brings a cleared note back",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Note string `path:"note"`
			Body NoteInput
		},
		) (*struct{ Body tasks.Note }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			n, err := t.Note(ctx, tasks.NoteInput{Task: in.ID, ID: in.Note, Text: in.Body.Text, Pin: in.Body.Pinned})
			return &struct{ Body tasks.Note }{n}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteTaskNote", Method: http.MethodDelete, Path: "/api/v1/tasks/{id}/notes/{note}", Tags: tags, Security: signedIn,
		Summary: "Clear a note; it is kept 7 days", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *noteRef) (*struct{}, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			_, err = t.Clear(ctx, tasks.ClearInput{Task: in.ID, Note: in.Note})
			return nil, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "getTaskObservation", Method: http.MethodGet, Path: "/api/v1/tasks/{id}/observations/{observation}", Tags: tags, Security: signedIn,
		Summary: "An observation with the text molo_look returned; the image, if kept, is at …/image",
	},
		func(ctx context.Context, in *observationRef) (*struct{ Body tasks.Observation }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			o, err := t.Observation(ctx, in.ID, in.Observation)
			return &struct{ Body tasks.Observation }{o}, taskError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteTaskObservation", Method: http.MethodDelete, Path: "/api/v1/tasks/{id}/observations/{observation}", Tags: tags, Security: signedIn,
		Summary: "Delete an observation", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *observationRef) (*struct{}, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			return nil, taskError(t.DeleteObservation(ctx, in.ID, in.Observation))
		})

	huma.Register(api, huma.Operation{
		OperationID: "compareTaskObservations", Method: http.MethodGet, Path: "/api/v1/tasks/{id}/compare", Tags: tags, Security: signedIn,
		Summary: "Diff two observations (ids, or labels for the newest with the label)",
	},
		func(ctx context.Context, in *struct {
			ID string `path:"id"`
			A  string `query:"a" required:"true"`
			B  string `query:"b" required:"true"`
		},
		) (*struct{ Body tasks.Comparison }, error) {
			t, err := s.taskStore(ctx)
			if err != nil {
				return nil, err
			}
			c, err := t.Compare(ctx, in.ID, in.A, in.B)
			return &struct{ Body tasks.Comparison }{c}, taskError(err)
		})

	mux.HandleFunc("GET /api/v1/tasks/{id}/observations/{observation}/image", s.serveObservationImage)
}

func (s *Server) taskStore(ctx context.Context) (*tasks.Store, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	if s.opts.Tasks == nil {
		return nil, huma.Error503ServiceUnavailable("tasks are not available")
	}
	return s.opts.Tasks, nil
}

func (s *Server) serveObservationImage(w http.ResponseWriter, r *http.Request) {
	if _, err := s.opts.Owner.Authenticate(r.Context(), request(r.Context()).cookie); err != nil {
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	if s.opts.Tasks == nil {
		http.NotFound(w, r)
		return
	}
	data, mime, err := s.opts.Tasks.Image(r.Context(), r.PathValue("id"), r.PathValue("observation"))
	switch {
	case errors.Is(err, tasks.ErrNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		s.opts.Logger.Warn("observation image", "err", err)
		http.Error(w, "the image could not be read", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=86400, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}

func (s *Server) taskDetail(ctx context.Context, t *tasks.Store, id string) (TaskDetail, error) {
	task, err := t.Get(ctx, id)
	if err != nil {
		return TaskDetail{}, err
	}
	all, err := t.Notes(ctx, task.ID, true)
	if err != nil {
		return TaskDetail{}, err
	}
	d := TaskDetail{Task: task, Notes: []tasks.Note{}, Cleared: []tasks.Note{}, Runs: []runs.Run{}}
	for _, n := range all {
		if n.DeletedAt != nil {
			d.Cleared = append(d.Cleared, n)
		} else {
			d.Notes = append(d.Notes, n)
		}
	}
	if d.Observations, err = t.Observations(ctx, tasks.ObservationsInput{Task: task.ID}); err != nil {
		return TaskDetail{}, err
	}
	if s.opts.Runs != nil {
		for _, l := range task.Links {
			if l.Kind != "script" {
				continue
			}
			list, err := s.opts.Runs.List(ctx, l.Ref, taskRunsPerScript)
			if err != nil {
				return TaskDetail{}, err
			}
			for _, r := range list {
				d.Runs = append(d.Runs, s.maskRun(r))
			}
		}
		slices.SortFunc(d.Runs, func(a, b runs.Run) int { return cmp.Compare(b.StartedAt.UnixNano(), a.StartedAt.UnixNano()) })
	}
	return d, nil
}

func (s *Server) maskRun(r runs.Run) runs.Run {
	if s.opts.Variables == nil {
		return r
	}
	r.Reason, r.Error = s.opts.Variables.Mask(r.Reason), s.opts.Variables.Mask(r.Error)
	if len(r.Result) > 0 {
		masked := []byte(s.opts.Variables.Mask(string(r.Result)))
		if !json.Valid(masked) {
			masked, _ = json.Marshal(string(masked))
		}
		r.Result = masked
	}
	return r
}

func taskError(err error) error {
	switch {
	case errors.Is(err, tasks.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, tasks.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	}
	return err
}
