package runs

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

const needsWeb = `web.* reads need "screen" and "web" in meta.needs`

// webLook checks a web.* read against the run's needs and decides whether
// it may see request headers and bodies.
func (b *backend) webLook(raw json.RawMessage) (json.RawMessage, error) {
	if !slices.Contains(b.caps, "web") || !slices.Contains(b.caps, "screen") {
		return nil, errors.New(needsWeb)
	}
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	if req, _ := p["request"].(string); req != "" && !slices.Contains(b.caps, "traffic") {
		return nil, errors.New(`web.request needs "traffic" in meta.needs as well as "web"`)
	}
	p["details"] = slices.Contains(b.caps, "traffic")
	return json.Marshal(p)
}

// webDo checks the web steps of a batch against the run's needs; only
// is web.*, which sends nothing else.
func (b *backend) webDo(raw json.RawMessage, only bool) error {
	var p struct {
		Steps []map[string]any `json:"steps"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("web: %w", err)
	}
	for _, st := range p.Steps {
		if _, ok := st["web"]; !ok {
			if only {
				return errors.New("web.* sends web steps only")
			}
			continue
		}
		if !slices.Contains(b.caps, "web") {
			return errors.New(`web steps need "web" in meta.needs`)
		}
		js, _ := st["js"].(string)
		if (st["web"] == "eval" || js != "") && !slices.Contains(b.caps, "web.eval") {
			return errors.New(`web.eval and web.wait({js}) need "web.eval" in meta.needs`)
		}
	}
	return nil
}
