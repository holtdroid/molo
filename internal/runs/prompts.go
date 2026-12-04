package runs

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	PromptWait     = 10 * time.Minute
	maxQuestion    = 300
	maxOption      = 80
	maxOptions     = 8
	maxAnswer      = 2000
	PromptChoose   = "choose"
	PromptConfirm  = "confirm"
	PromptInput    = "input"
	InputCode      = "code"
	InputText      = "text"
	InputNumber    = "number"
	errNoAnswer    = "the owner didn't answer within %s"
	errOwnerCancel = "the owner declined to answer"
)

var ErrPromptGone = errors.New("runs: the question was answered or expired")

// Prompt is a question a running script asks the owner with owner.choose,
// owner.confirm or owner.input; it waits in the panel for up to 10 minutes.
type Prompt struct {
	ID        string    `json:"id"`
	Run       string    `json:"run"`
	Script    string    `json:"script"`
	Name      string    `json:"name" doc:"the script's name"`
	Device    string    `json:"device"`
	Kind      string    `json:"kind" enum:"choose,confirm,input"`
	Question  string    `json:"question"`
	Options   []string  `json:"options,omitempty" doc:"choose: what the owner picks from"`
	Input     string    `json:"input,omitempty" enum:"code,text,number" doc:"input: what the owner types; code is decoded from a picture by the server or pasted as text"`
	AskedAt   time.Time `json:"askedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Answer is the owner's reply; Cancel declines.
type Answer struct {
	Choice    *int
	Confirmed *bool
	Value     string
	Cancel    bool
}

type pending struct {
	prompt Prompt
	answer chan Answer
}

// Prompts lists the open questions of running scripts, oldest first.
func (r *Runner) Prompts() []Prompt {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Prompt, 0, len(r.prompts))
	for _, p := range r.prompts {
		out = append(out, p.prompt)
	}
	slices.SortFunc(out, func(a, b Prompt) int { return a.AskedAt.Compare(b.AskedAt) })
	return out
}

// Answer replies to an open question.
func (r *Runner) Answer(id string, a Answer) error {
	r.mu.Lock()
	p := r.prompts[id]
	r.mu.Unlock()
	if p == nil {
		return ErrPromptGone
	}
	if !a.Cancel {
		if err := checkAnswer(p.prompt, &a); err != nil {
			return err
		}
	}
	select {
	case p.answer <- a:
		r.mu.Lock()
		delete(r.prompts, id)
		r.mu.Unlock()
		return nil
	default:
		return ErrPromptGone
	}
}

func checkAnswer(p Prompt, a *Answer) error {
	switch p.Kind {
	case PromptChoose:
		if a.Choice == nil || *a.Choice < 0 || *a.Choice >= len(p.Options) {
			return fmt.Errorf("%w: choice is the index of one of %d options", ErrInvalid, len(p.Options))
		}
	case PromptConfirm:
		if a.Confirmed == nil {
			return fmt.Errorf("%w: confirmed is true or false", ErrInvalid)
		}
	case PromptInput:
		a.Value = strings.TrimSpace(a.Value)
		if a.Value == "" || utf8.RuneCountInString(a.Value) > maxAnswer || !utf8.ValidString(a.Value) {
			return fmt.Errorf("%w: value is 1 to %d characters", ErrInvalid, maxAnswer)
		}
		if p.Input == InputNumber {
			if _, err := strconv.ParseFloat(a.Value, 64); err != nil {
				return fmt.Errorf("%w: value must be a number", ErrInvalid)
			}
		}
	}
	return nil
}

type askParams struct {
	Kind     string   `json:"kind"`
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Input    string   `json:"input"`
}

func (b *backend) ask(ctx context.Context, raw json.RawMessage) (any, error) {
	var p askParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("owner.%s: %w", p.Kind, err)
	}
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" || utf8.RuneCountInString(p.Question) > maxQuestion {
		return nil, fmt.Errorf("owner.%s needs a question of 1 to %d characters", p.Kind, maxQuestion)
	}
	switch p.Kind {
	case PromptChoose:
		if len(p.Options) < 2 || len(p.Options) > maxOptions {
			return nil, fmt.Errorf("owner.choose takes 2 to %d options", maxOptions)
		}
		for i, o := range p.Options {
			o = strings.TrimSpace(o)
			if o == "" || utf8.RuneCountInString(o) > maxOption {
				return nil, fmt.Errorf("owner.choose: option %d is 1 to %d characters", i+1, maxOption)
			}
			p.Options[i] = b.mask(o)
		}
	case PromptConfirm:
		p.Options = nil
	case PromptInput:
		p.Input = cmp.Or(p.Input, InputText)
		if p.Input != InputCode && p.Input != InputText && p.Input != InputNumber {
			return nil, fmt.Errorf(`owner.input kind is "code", "text" or "number", not %q`, p.Input)
		}
		p.Options = nil
	default:
		return nil, fmt.Errorf("unknown owner question %q", p.Kind)
	}
	run := b.l.snapshot()
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	now := b.r.opts.Now().UTC()
	pr := &pending{prompt: Prompt{
		ID: "q_" + hex.EncodeToString(idb), Run: run.ID, Script: run.Slug, Name: b.meta.Name, Device: run.Device, Kind: p.Kind,
		Question: b.mask(p.Question), Options: p.Options, AskedAt: now, ExpiresAt: now.Add(PromptWait),
	}, answer: make(chan Answer, 1)}
	if p.Kind == PromptInput {
		pr.prompt.Input = p.Input
	}
	b.r.mu.Lock()
	b.r.prompts[pr.prompt.ID] = pr
	b.r.mu.Unlock()
	defer func() {
		b.r.mu.Lock()
		delete(b.r.prompts, pr.prompt.ID)
		b.r.mu.Unlock()
	}()
	b.l.line(now, "log", b.prefix+"asked the owner: "+pr.prompt.Question, "")
	if b.r.opts.OnPrompt != nil {
		b.r.opts.OnPrompt(pr.prompt)
	}
	t := time.NewTimer(PromptWait)
	defer t.Stop()
	select {
	case a := <-pr.answer:
		if a.Cancel {
			return nil, errors.New(errOwnerCancel)
		}
		switch p.Kind {
		case PromptChoose:
			return p.Options[*a.Choice], nil
		case PromptConfirm:
			return *a.Confirmed, nil
		}
		return a.Value, nil
	case <-t.C:
		return nil, fmt.Errorf(errNoAnswer, PromptWait)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
