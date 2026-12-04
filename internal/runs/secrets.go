package runs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/holtdroid/molo/internal/vars"
)

func (b *backend) mask(s string) string {
	if b.r.opts.Vars != nil {
		s = b.r.opts.Vars.Mask(s)
	}
	b.mu.Lock()
	m := b.masker
	b.mu.Unlock()
	return m.Mask(s)
}

func (b *backend) remember(values ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.values = append(b.values, values...)
	b.masker = vars.NewMasker(b.values)
}

func (b *backend) maskValue(v any) any {
	switch v := v.(type) {
	case string:
		return b.mask(v)
	case []any:
		for i := range v {
			v[i] = b.maskValue(v[i])
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[b.mask(k)] = b.maskValue(x)
		}
		return out
	}
	return v
}

func (b *backend) maskJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return json.RawMessage(`"***"`)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(b.maskValue(v)); err != nil {
		return json.RawMessage(`"***"`)
	}
	return json.RawMessage(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func (b *backend) masked(v any, err error) (any, error) {
	if err != nil {
		return nil, errors.New(b.mask(err.Error()))
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return b.maskValue(out), nil
}

func (b *backend) store() (Vars, error) {
	if b.r.opts.Vars == nil {
		return nil, errors.New("variables are not available on this server")
	}
	return b.r.opts.Vars, nil
}

func (b *backend) varsGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var p struct{ Name string }
	_ = json.Unmarshal(raw, &p)
	if !slices.Contains(b.meta.Vars, p.Name) {
		return nil, fmt.Errorf("vars.get(%q): add %q to meta.vars", p.Name, p.Name)
	}
	st, err := b.store()
	if err != nil {
		return nil, err
	}
	v, err := st.Get(ctx, b.l.run.Slug, p.Name)
	if errors.Is(err, vars.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("vars.get(%q): %w", p.Name, err)
	}
	if v.Kind != vars.KindVar {
		return nil, fmt.Errorf("%s is a %s: use secret() or login.* so the value stays out of the script", p.Name, v.Kind)
	}
	return v.Value, nil
}

func (b *backend) login(ctx context.Context, entry string) (vars.Login, error) {
	if !slices.Contains(b.meta.Secrets, entry) {
		return vars.Login{}, fmt.Errorf("login %q: add %q to meta.secrets", entry, entry)
	}
	if err := b.aiKey(ctx, entry); err != nil {
		return vars.Login{}, err
	}
	st, err := b.store()
	if err != nil {
		return vars.Login{}, err
	}
	l, err := st.Login(ctx, b.l.run.Slug, entry)
	if errors.Is(err, vars.ErrNotFound) {
		return l, fmt.Errorf("login %s is not set; ask the owner for it (molo_studio vars.request)", entry)
	}
	if err != nil {
		return l, err
	}
	b.remember(l.Password, l.TOTP)
	return l, nil
}

func (b *backend) secret(ctx context.Context, handle map[string]any) (string, error) {
	if name, ok := handle["$totp"].(string); ok {
		l, err := b.login(ctx, name)
		if err != nil {
			return "", err
		}
		code, _, err := l.Code(b.r.opts.Now())
		if err != nil {
			return "", err
		}
		b.remember(code)
		return code, nil
	}
	name, _ := handle["$secret"].(string)
	if !slices.Contains(b.meta.Secrets, name) {
		return "", fmt.Errorf("secret(%q): add %q to meta.secrets", name, name)
	}
	if err := b.aiKey(ctx, name); err != nil {
		return "", err
	}
	st, err := b.store()
	if err != nil {
		return "", err
	}
	v, err := st.Get(ctx, b.l.run.Slug, name)
	if errors.Is(err, vars.ErrNotFound) {
		return "", fmt.Errorf("secret %s is not set; ask the owner for it (molo_studio vars.request)", name)
	}
	if err != nil {
		return "", err
	}
	if v.Kind != vars.KindSecret {
		return "", fmt.Errorf("%s is a %s, not a secret", name, v.Kind)
	}
	b.remember(v.Value)
	return v.Value, nil
}

// typeSecrets puts the values behind secret() and login.totp() handles into
// the text of type steps; a handle anywhere else is refused.
func (b *backend) typeSecrets(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if !strings.Contains(string(raw), `"$secret"`) && !strings.Contains(string(raw), `"$totp"`) {
		return raw, nil
	}
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	steps, _ := p["steps"].([]any)
	for _, s := range steps {
		step, _ := s.(map[string]any)
		key := "type"
		if op, _ := step["web"].(string); op == "fill" || op == "type" {
			key = "value"
		}
		handle, ok := step[key].(map[string]any)
		if !ok {
			continue
		}
		value, err := b.secret(ctx, handle)
		if err != nil {
			return nil, err
		}
		step[key] = value
	}
	out, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if leftover(p) {
		return nil, errors.New("a secret() or login.totp() handle can only be the text of a type step or the value of web.fill and web.type")
	}
	return out, nil
}

func leftover(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		if _, ok := v["$secret"]; ok {
			return true
		}
		if _, ok := v["$totp"]; ok {
			return true
		}
		for _, x := range v {
			if leftover(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, leftover)
	}
	return false
}

func (b *backend) loginFill(ctx context.Context, device string, raw json.RawMessage) (any, error) {
	var p struct {
		Entry    string `json:"entry"`
		Username any    `json:"username"`
		Password any    `json:"password"`
		Submit   bool   `json:"submit"`
		Note     string `json:"note"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("login.fill: %w", err)
	}
	if p.Username == nil && p.Password == nil {
		return nil, errors.New("login.fill needs a username or password field: {username: selector, password: selector}")
	}
	l, err := b.login(ctx, p.Entry)
	if err != nil {
		return nil, err
	}
	note := clip(p.Note, maxNote)
	if note == "" {
		note = "login.fill " + p.Entry
	}
	var steps []map[string]any
	if p.Username != nil {
		if l.Username == "" {
			return nil, fmt.Errorf("login %s has no username", p.Entry)
		}
		steps = append(steps, map[string]any{"type": l.Username, "into": p.Username, "note": note + ": username"})
	}
	if p.Password != nil {
		st := map[string]any{"type": l.Password, "into": p.Password, "note": note + ": password"}
		if p.Submit {
			st["submit"] = true
		}
		steps = append(steps, st)
	}
	params, err := json.Marshal(map[string]any{"steps": steps, "observe": "none", "note": note})
	if err != nil {
		return nil, err
	}
	return b.masked(b.device(ctx, func(ctx context.Context) (any, error) { return b.r.opts.Device.ScriptDo(ctx, b.actor, device, params) }))
}
