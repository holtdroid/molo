package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var fakeSleep = regexp.MustCompile(`\[fake:sleep ([^\]]+)\]`)

func runFake(ctx context.Context, req TaskRequest, emit func(Event)) *Result {
	emit(Event{Type: EventInit, Text: BackendFake})
	if m := fakeSleep.FindStringSubmatch(req.Prompt); m != nil {
		d, _ := time.ParseDuration(m[1])
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return &Result{Status: StatusFailed, Code: CodeFailed, Error: ctx.Err().Error()}
		}
	}
	res := &Result{Status: StatusOK, Turns: 1, Model: BackendFake}
	if req.Mode == ModeAct {
		text, isErr, err := fakeLook(ctx, req.MCP, emit)
		if err != nil {
			return &Result{Status: StatusFailed, Code: CodeFailed, Error: err.Error(), Model: BackendFake}
		}
		res.Answer = "fake: looked at the devices\n" + firstLine(text)
		if isErr {
			res.Answer = "fake: molo_look failed\n" + firstLine(text)
		}
	} else {
		p := []rune(req.Prompt)
		res.Answer = "fake: " + string(p[:min(len(p), 60)])
	}
	emit(Event{Type: EventText, Text: res.Answer})
	if len(req.Schema) > 0 {
		var s any
		_ = json.Unmarshal(req.Schema, &s)
		res.Structured, _ = json.Marshal(fakeValue(s))
	}
	return res
}

type bearerTransport struct {
	token string
	next  http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

func fakeLook(ctx context.Context, srv *MCPServer, emit func(Event)) (string, bool, error) {
	hc := &http.Client{Transport: bearerTransport{token: srv.Token, next: http.DefaultTransport}}
	client := mcp.NewClient(&mcp.Implementation{Name: "molo-agentd-fake", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return "", false, err
	}
	defer cs.Close()
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		return "", false, err
	}
	names := make([]string, len(list.Tools))
	for i, t := range list.Tools {
		names[i] = t.Name
	}
	emit(Event{Type: EventLog, Text: "tools: " + strings.Join(names, ", ")})
	args := map[string]any{"action": "devices", "note": "fake agent: listing devices"}
	raw, _ := json.Marshal(args)
	emit(Event{Type: EventToolCall, Tool: "molo_look", ToolID: "fake-1", Args: raw})
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "molo_look", Arguments: args})
	if err != nil {
		return "", false, err
	}
	var parts []string
	for _, c := range res.Content {
		switch c := c.(type) {
		case *mcp.TextContent:
			parts = append(parts, c.Text)
		case *mcp.ImageContent:
			parts = append(parts, "[image]")
		}
	}
	text := strings.Join(parts, "\n")
	emit(Event{Type: EventToolResult, Tool: "molo_look", ToolID: "fake-1", Text: text, IsError: res.IsError})
	return text, res.IsError, nil
}

// fakeValue is the smallest value that satisfies a simple JSON Schema.
func fakeValue(schema any) any {
	m, ok := schema.(map[string]any)
	if !ok {
		return nil
	}
	if e, ok := m["enum"].([]any); ok && len(e) > 0 {
		return e[0]
	}
	if c, ok := m["const"]; ok {
		return c
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if l, ok := m[k].([]any); ok && len(l) > 0 {
			return fakeValue(l[0])
		}
	}
	t, _ := m["type"].(string)
	if l, ok := m["type"].([]any); ok && len(l) > 0 {
		if slices.Contains(l, any("null")) {
			return nil
		}
		t, _ = l[0].(string)
	}
	if t == "" && m["properties"] != nil {
		t = "object"
	}
	switch t {
	case "object":
		out := map[string]any{}
		props, _ := m["properties"].(map[string]any)
		for k, v := range props {
			out[k] = fakeValue(v)
		}
		return out
	case "array":
		out := []any{}
		n, _ := m["minItems"].(float64)
		for range int(n) {
			out = append(out, fakeValue(m["items"]))
		}
		return out
	case "string":
		return ""
	case "number", "integer":
		return 0
	case "boolean":
		return false
	}
	return nil
}
