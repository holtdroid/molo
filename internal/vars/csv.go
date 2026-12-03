package vars

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/holtdroid/molo/internal/apps"
)

const (
	MaxImportBytes = 2 << 20
	maxImportRows  = 5000
)

type ImportedLogin struct {
	Line  int
	Login Login
}

var columns = map[string][]string{
	"type":     {"type"},
	"title":    {"name", "title"},
	"url":      {"login_uri", "url", "website", "urls"},
	"username": {"login_username", "username", "user name", "login"},
	"password": {"login_password", "password"},
	"totp":     {"login_totp", "otpauth", "totp", "one-time password", "otp"},
	"notes":    {"notes", "note"},
}

// ParseCSV reads a Bitwarden, 1Password or Chrome password export.
func ParseCSV(data []byte) (string, []ImportedLogin, []SkippedLine, error) {
	if len(data) > MaxImportBytes {
		return "", nil, nil, fmt.Errorf("%w: the file is larger than %d MB", ErrInvalid, MaxImportBytes>>20)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return "", nil, nil, fmt.Errorf("%w: not a CSV file with a header row", ErrInvalid)
	}
	idx := map[string]int{}
	var names []string
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(h))
		names = append(names, h)
		for field, aliases := range columns {
			if _, seen := idx[field]; !seen && slices.Contains(aliases, h) {
				idx[field] = i
			}
		}
	}
	if _, ok := idx["password"]; !ok {
		return "", nil, nil, fmt.Errorf("%w: no password column; export from Bitwarden, 1Password or Chrome as CSV", ErrInvalid)
	}
	format := "1password"
	switch {
	case slices.Contains(names, "login_password"):
		format = "bitwarden"
	case slices.Contains(names, "name") && slices.Contains(names, "url") && !slices.Contains(names, "title"):
		format = "chrome"
	}
	var out []ImportedLogin
	var skipped []SkippedLine
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line, _ := r.FieldPos(0)
		if err != nil {
			return "", nil, nil, fmt.Errorf("%w: line %d: %w", ErrInvalid, line, err)
		}
		if len(out)+len(skipped) >= maxImportRows {
			return "", nil, nil, fmt.Errorf("%w: more than %d rows", ErrInvalid, maxImportRows)
		}
		get := func(field string) string {
			i, ok := idx[field]
			if !ok || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		if t := get("type"); t != "" && t != "login" {
			skipped = append(skipped, SkippedLine{Line: line, Reason: "not a login (" + clipRunes(t, 20) + ")"})
			continue
		}
		if get("password") == "" {
			skipped = append(skipped, SkippedLine{Line: line, Reason: "no password"})
			continue
		}
		l := Login{Title: get("title"), Username: get("username"), Password: rec[idx["password"]], TOTP: get("totp"), Notes: get("notes")}
		l.Apps, l.Sites = bindings(get("url"))
		if l.Title == "" {
			l.Title = cmpOr(hostOf(l.Sites), l.Username)
		}
		out = append(out, ImportedLogin{Line: line, Login: l})
	}
	return format, out, skipped, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func hostOf(sites []string) string {
	if len(sites) == 0 {
		return ""
	}
	u, _ := url.Parse(sites[0])
	return u.Hostname()
}

// bindings splits a URL cell into packages (androidapp://pkg from Bitwarden,
// android://hash@pkg/ from Chrome) and site origins.
func bindings(cell string) ([]string, []string) {
	var pkgs, sites []string
	for _, raw := range strings.FieldsFunc(cell, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' }) {
		switch {
		case strings.HasPrefix(raw, "androidapp://"):
			pkgs = append(pkgs, strings.TrimSuffix(strings.TrimPrefix(raw, "androidapp://"), "/"))
		case strings.HasPrefix(raw, "android://"):
			rest := strings.TrimPrefix(raw, "android://")
			if _, after, ok := strings.Cut(rest, "@"); ok {
				rest = after
			}
			pkgs = append(pkgs, strings.TrimSuffix(rest, "/"))
		default:
			if o, err := Origin(raw); err == nil {
				sites = append(sites, o)
			}
		}
	}
	pkgs = slices.DeleteFunc(pkgs, func(p string) bool { return apps.Valid(p) != nil })
	return pkgs[:min(len(pkgs), maxBindings)], sites[:min(len(sites), maxBindings)]
}
