package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	maxResponse      = 1 << 20
	anthropicVersion = "2026-10-21"
)

type request struct {
	system    string
	input     string
	schema    map[string]any
	maxTokens int
}

type response struct {
	text string
	in   int64
	out  int64
}

func (s *Service) send(ctx context.Context, p Provider, key string, r request) (response, error) {
	if p.Kind == KindAnthropic {
		return s.anthropic(ctx, p, key, r)
	}
	return s.openai(ctx, p, key, r)
}

func (s *Service) post(ctx context.Context, endpoint string, header http.Header, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return fail(CodeProvider, "bad provider URL")
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.opts.HTTP.Do(req)
	if err != nil {
		if uerr, ok := errors.AsType[*url.Error](err); ok {
			err = uerr.Err
		}
		return fail(CodeProvider, "the provider is unreachable: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fail(CodeProvider, "reading the answer: %v", err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error json.RawMessage `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		var msg struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &msg) != nil || msg.Message == "" {
			_ = json.Unmarshal(e.Error, &msg.Message)
		}
		if msg.Message == "" {
			msg.Message = http.StatusText(resp.StatusCode)
		}
		return fail(CodeProvider, "HTTP %d: %s", resp.StatusCode, msg.Message)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fail(CodeProvider, "the answer is not JSON")
	}
	return nil
}

func (s *Service) openai(ctx context.Context, p Provider, key string, r request) (response, error) {
	body := map[string]any{
		"model": p.Model,
		"messages": []map[string]string{
			{"role": "system", "content": r.system},
			{"role": "user", "content": r.input},
		},
	}
	if u, err := url.Parse(p.base()); err == nil && u.Host == "api.openai.com" {
		body["max_completion_tokens"] = r.maxTokens
	} else {
		body["max_tokens"] = r.maxTokens
	}
	if r.schema != nil {
		body["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "result", "strict": true, "schema": r.schema},
		}
	}
	h := http.Header{}
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
				Refusal string  `json:"refusal"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := s.post(ctx, p.base()+"/chat/completions", h, body, &out); err != nil {
		return response{}, err
	}
	res := response{in: out.Usage.PromptTokens, out: out.Usage.CompletionTokens}
	if len(out.Choices) == 0 {
		return res, fail(CodeProvider, "the answer has no choices")
	}
	c := out.Choices[0]
	if c.Message.Content != nil {
		res.text = *c.Message.Content
	}
	switch {
	case c.Message.Refusal != "":
		return res, fail(CodeProvider, "the model refused: %s", c.Message.Refusal)
	case c.FinishReason == "length":
		return res, fail(CodeOutput, "the answer hit the output cap of %d tokens", r.maxTokens)
	case c.FinishReason == "content_filter":
		return res, fail(CodeProvider, "the provider's content filter stopped the answer")
	}
	return res, nil
}

func (s *Service) anthropic(ctx context.Context, p Provider, key string, r request) (response, error) {
	body := map[string]any{
		"model":      p.Model,
		"max_tokens": r.maxTokens,
		"system":     r.system,
		"messages":   []map[string]string{{"role": "user", "content": r.input}},
	}
	if r.schema != nil {
		body["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": r.schema}}
	}
	h := http.Header{}
	h.Set("anthropic-version", anthropicVersion)
	if key != "" {
		h.Set("x-api-key", key)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := s.post(ctx, p.base()+"/v1/messages", h, body, &out); err != nil {
		return response{}, err
	}
	res := response{
		in:  out.Usage.InputTokens + out.Usage.CacheCreationInputTokens + out.Usage.CacheReadInputTokens,
		out: out.Usage.OutputTokens,
	}
	var text strings.Builder
	for _, b := range out.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	res.text = text.String()
	switch out.StopReason {
	case "refusal":
		return res, fail(CodeProvider, "the model declined the request")
	case "max_tokens":
		return res, fail(CodeOutput, "the answer hit the output cap of %d tokens", r.maxTokens)
	}
	return res, nil
}

func decodeStructured(text string, schema map[string]any) (json.RawMessage, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```"), "```")
	var v any
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &v); err != nil {
		return nil, fail(CodeOutput, "the model's answer is not JSON")
	}
	if err := validate(schema, v, "$"); err != nil {
		return nil, fail(CodeOutput, "the model's answer does not match the schema: %v", err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("ai: %w", err)
	}
	return out, nil
}
