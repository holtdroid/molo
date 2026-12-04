package traffic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
)

// Flow is a finished flow as agents and scripts see it in a list: no
// headers and no bodies.
type Flow struct {
	ID          string `json:"id"`
	Seq         int64  `json:"seq"`
	At          string `json:"at,omitempty" doc:"when it finished, RFC 3339"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Size        int64  `json:"size,omitempty"`
	MS          int64  `json:"ms,omitempty"`
	Tunnel      bool   `json:"tunnel,omitempty" doc:"HTTPS passed through without decrypting"`
	Error       string `json:"error,omitempty"`
}

func Summary(f contract.DevToolsRequest) Flow {
	out := Flow{
		ID: f.ID, Seq: f.Seq, Method: f.Method, URL: f.URL, Status: f.Status, ContentType: f.MimeType, Size: f.Size,
		Tunnel: f.Tunnel, Error: f.Error,
	}
	if f.WallEnd > 0 {
		out.At = time.UnixMilli(f.WallEnd).UTC().Format(time.RFC3339Nano)
	}
	if f.End > f.Start {
		out.MS = f.End - f.Start
	}
	return out
}

func Summaries(list []contract.DevToolsRequest) []Flow {
	out := make([]Flow, 0, len(list))
	for _, f := range list {
		out = append(out, Summary(f))
	}
	return out
}

// Detail is one flow with headers and bodies, the bodies cut to a size.
type Detail struct {
	Flow
	RequestHeaders  map[string]string `json:"requestHeaders,omitempty"`
	RequestBody     string            `json:"requestBody,omitempty"`
	ResponseHeaders map[string]string `json:"responseHeaders,omitempty"`
	Body            string            `json:"body,omitempty"`
	BodyBytes       int               `json:"bodyBytes,omitempty" doc:"the body's length before it was cut here"`
	Cut             bool              `json:"cut,omitempty" doc:"a body was cut here or by the agent"`
	BodySkipped     string            `json:"bodySkipped,omitempty" doc:"why there is no body: binary or media, too big, base64, or none kept"`
	Redirect        string            `json:"redirect,omitempty"`
}

// Details renders f with its bodies cut to maxBody bytes; JSON bodies are
// compacted first.
func Details(f contract.DevToolsRequest, maxBody int) Detail {
	d := Detail{
		Flow: Summary(f), RequestHeaders: f.RequestHeaders, ResponseHeaders: f.ResponseHeaders, BodySkipped: f.BodySkipped,
		Redirect: f.Redirect, Cut: f.BodyTruncated || f.PostDataTruncated,
	}
	var cut bool
	d.RequestBody, cut = trim(f.PostData, maxBody/4)
	d.Cut = d.Cut || cut
	switch {
	case f.BodyBase64:
		d.BodySkipped = "base64"
	case f.Body != "":
		body := compact(f.Body)
		d.BodyBytes = len(body)
		d.Body, cut = trim(body, maxBody)
		d.Cut = d.Cut || cut
	}
	return d
}

// Masked runs mask over a flow's text before Details cuts its bodies, so a
// cut never leaves the head of a secret behind.
func Masked(f contract.DevToolsRequest, mask func(string) string) contract.DevToolsRequest {
	if mask == nil {
		return f
	}
	f.URL, f.PostData, f.Body, f.Redirect, f.Error = mask(f.URL), mask(f.PostData), mask(f.Body), mask(f.Redirect), mask(f.Error)
	f.RequestHeaders, f.ResponseHeaders = maskHeaders(f.RequestHeaders, mask), maskHeaders(f.ResponseHeaders, mask)
	return f
}

func maskHeaders(h map[string]string, mask func(string) string) map[string]string {
	if h == nil {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[mask(k)] = mask(v)
	}
	return out
}

// JSON parses a flow's response body.
func JSON(f contract.DevToolsRequest) (any, error) {
	var v any
	err := json.Unmarshal([]byte(f.Body), &v)
	return v, err
}

func compact(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || (t[0] != '{' && t[0] != '[') {
		return s
	}
	var b bytes.Buffer
	if json.Compact(&b, []byte(t)) != nil {
		return s
	}
	return b.String()
}

func trim(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	cut := s[:n]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "…", true
}

// Filter narrows a list of flows; every field set must match.
type Filter struct {
	Host        string `json:"host,omitempty" jsonschema:"the URL's host or a subdomain of it"`
	Path        string `json:"path,omitempty" jsonschema:"the URL's path starts with this"`
	Contains    string `json:"contains,omitempty" jsonschema:"the URL contains this, ignoring case"`
	Method      string `json:"method,omitempty" jsonschema:"the request method"`
	Status      string `json:"status,omitempty" jsonschema:"a status code or a class such as 4xx"`
	ContentType string `json:"contentType,omitempty" jsonschema:"the response's media type contains this, e.g. json"`
}

func (f Filter) Query() contract.MITMQuery {
	return contract.MITMQuery{Host: f.Host, Path: f.Path, Contains: f.Contains, Method: f.Method, Status: f.Status, ContentType: f.ContentType}
}

// Since is where a window of flows starts.
type Since struct {
	Seq  int64
	Time time.Time
	Task bool
}

// ParseSince reads a seq number, "task", an RFC 3339 time or a duration
// back from now such as 5m; nil and "" are no start.
func ParseSince(v any, now time.Time) (Since, error) {
	switch t := v.(type) {
	case nil:
		return Since{}, nil
	case float64:
		if t < 0 || t != float64(int64(t)) {
			return Since{}, fmt.Errorf("%w: since is a seq number, not %v", ErrInvalid, t)
		}
		return Since{Seq: int64(t)}, nil
	case int64:
		return Since{Seq: max(t, 0)}, nil
	case string:
		s := strings.TrimSpace(t)
		switch s {
		case "":
			return Since{}, nil
		case "task":
			return Since{Task: true}, nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 0 {
			return Since{Seq: n}, nil
		}
		if at, err := time.Parse(time.RFC3339, s); err == nil {
			return Since{Time: at}, nil
		}
		if d, err := time.ParseDuration(strings.TrimPrefix(s, "-")); err == nil && d > 0 {
			return Since{Time: now.Add(-d)}, nil
		}
	}
	return Since{}, fmt.Errorf(`%w: since is a seq number, "task", an RFC 3339 time or a duration such as 5m`, ErrInvalid)
}

// Apply sets the start on q; task is the seq a "task" window starts after.
func (s Since) Apply(q *contract.MITMQuery, task int64) {
	switch {
	case s.Task:
		q.Since = task
	case s.Seq > 0:
		q.Since = s.Seq
	case !s.Time.IsZero():
		q.SinceTime = max(s.Time.UnixMilli(), 1)
	}
}
