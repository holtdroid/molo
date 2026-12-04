package agentd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Client is the Molo server's side of the daemon API.
type Client struct {
	base   string
	secret string
	hc     *http.Client
}

// Error is a non-2xx answer from the daemon.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("molo-agentd: HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("molo-agentd: %s: %s", e.Code, e.Message)
}

func NewClient(baseURL, secret string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), secret: secret, hc: hc}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return readError(resp)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func readError(resp *http.Response) error {
	e := &Error{Status: resp.StatusCode}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var eb ErrorBody
	if json.Unmarshal(b, &eb) == nil && eb.Code != "" {
		e.Code, e.Message = eb.Code, eb.Message
	} else {
		e.Message = strings.TrimSpace(string(b))
	}
	return e
}

func (c *Client) Health(ctx context.Context) (Health, error) {
	var h Health
	return h, c.do(ctx, http.MethodGet, "/v1/health", nil, &h)
}

func (c *Client) Start(ctx context.Context, req TaskRequest) (TaskState, error) {
	var st TaskState
	return st, c.do(ctx, http.MethodPost, "/v1/tasks", req, &st)
}

func (c *Client) Task(ctx context.Context, id string) (TaskState, error) {
	var st TaskState
	return st, c.do(ctx, http.MethodGet, "/v1/tasks/"+url.PathEscape(id), nil, &st)
}

func (c *Client) Cancel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/tasks/"+url.PathEscape(id), nil, nil)
}

// Events calls fn for every event with seq > after, live, until the result
// event, an error from fn, or the end of ctx.
func (c *Client) Events(ctx context.Context, id string, after int, fn func(Event) error) error {
	u := c.base + "/v1/tasks/" + url.PathEscape(id) + "/events?after=" + strconv.Itoa(after)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readError(resp)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var data []byte
	for sc.Scan() {
		line := sc.Bytes()
		switch {
		case bytes.HasPrefix(line, []byte("data:")):
			data = append(data, bytes.TrimPrefix(bytes.TrimPrefix(line, []byte("data:")), []byte(" "))...)
		case len(line) == 0 && len(data) > 0:
			var e Event
			if err := json.Unmarshal(data, &e); err != nil {
				return fmt.Errorf("molo-agentd: bad event: %w", err)
			}
			data = data[:0]
			if err := fn(e); err != nil {
				return err
			}
			if e.Type == EventResult {
				return nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("molo-agentd: event stream ended before the result")
}

func (c *Client) Backend(ctx context.Context, name string) (Backend, error) {
	return c.backendCall(ctx, http.MethodGet, name, "", nil)
}

func (c *Client) Install(ctx context.Context, name string) (Backend, error) {
	return c.backendCall(ctx, http.MethodPost, name, "/install", nil)
}

func (c *Client) Login(ctx context.Context, name string) (Backend, error) {
	return c.backendCall(ctx, http.MethodPost, name, "/login", nil)
}

func (c *Client) LoginCode(ctx context.Context, name, code string) (Backend, error) {
	return c.backendCall(ctx, http.MethodPost, name, "/login/code", CodeInput{Code: code})
}

func (c *Client) Logout(ctx context.Context, name string) (Backend, error) {
	return c.backendCall(ctx, http.MethodDelete, name, "/login", nil)
}

func (c *Client) backendCall(ctx context.Context, method, name, suffix string, in any) (Backend, error) {
	var b Backend
	return b, c.do(ctx, method, "/v1/backends/"+url.PathEscape(name)+suffix, in, &b)
}
