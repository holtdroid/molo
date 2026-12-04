package tasks

import (
	"context"
	"strings"

	"github.com/holtdroid/holtdroid/mcpfmt"
)

type Comparison struct {
	A    Observation `json:"a"`
	B    Observation `json:"b"`
	Diff string      `json:"diff"`
}

// Compare diffs two observations of a task the way molo_do's observe=diff
// does: a and b are ids or labels (the newest observation with the label).
func (s *Store) Compare(ctx context.Context, task, a, b string) (Comparison, error) {
	row, err := s.row(ctx, task)
	if err != nil {
		return Comparison{}, err
	}
	oa, err := s.Observation(ctx, row.ID, a)
	if err != nil {
		return Comparison{}, err
	}
	ob, err := s.Observation(ctx, row.ID, b)
	if err != nil {
		return Comparison{}, err
	}
	diff := mcpfmt.DiffUI(formatted(oa), formatted(ob))
	if oa.Action != ob.Action {
		diff = "observations of different actions (" + oa.Action + ", " + ob.Action + ")\n" + diff
	}
	oa.Text, ob.Text = "", ""
	return Comparison{A: oa, B: ob, Diff: diff}, nil
}

func formatted(o Observation) mcpfmt.FormattedUI {
	text := strings.TrimSpace(o.Text)
	if rest, ok := strings.CutPrefix(text, `<untrusted source="screen">`); ok {
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "</untrusted>"))
	}
	lines := strings.Split(text, "\n")
	f := mcpfmt.FormattedUI{Text: text}
	if o.Action == "ui" && len(lines) > 0 {
		f.Header, lines = lines[0], lines[1:]
	} else {
		f.Header = o.Action
	}
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			f.Lines = append(f.Lines, l)
		}
	}
	return f
}
