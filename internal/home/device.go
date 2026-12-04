package home

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/holtdroid/holtdroid/apk"

	"github.com/holtdroid/molo/internal/apps"
)

// ErrSilent means Molo Home didn't answer: it isn't installed yet or is an
// older build without the receiver.
var ErrSilent = errors.New("home: molo home didn't answer")

// App is a launchable app as the device names it.
type App struct {
	Package string
	Label   string
}

const receiver = "am broadcast -n " + Package + "/.Apps"

// DeviceApps asks Molo Home for the launchable apps and their labels in the
// device's language.
func DeviceApps(ctx context.Context, r apps.Runner) ([]App, error) {
	data, err := ask(ctx, r, receiver)
	if err != nil {
		return nil, err
	}
	list := []App{}
	for line := range strings.Lines(data) {
		pkg, label, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		if !ok || apps.Valid(pkg) != nil || Hidden(pkg) {
			continue
		}
		list = append(list, App{Package: pkg, Label: label})
	}
	return list, nil
}

// DeviceIcon is the app's icon as the device draws it, normalized like the
// icons read from builds, and its label.
func DeviceIcon(ctx context.Context, r apps.Runner, pkg string) ([]byte, string, error) {
	if err := apps.Valid(pkg); err != nil {
		return nil, "", err
	}
	data, err := ask(ctx, r, receiver+" --es package "+pkg)
	if err != nil {
		return nil, "", err
	}
	label, b64, ok := strings.Cut(data, "\t")
	if !ok {
		return nil, "", fmt.Errorf("%w for %s", apps.ErrNoIcon, pkg)
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", fmt.Errorf("home: icon of %s: %w", pkg, err)
	}
	png, err := apk.NormalizeIcon(raw)
	if err != nil {
		return nil, "", fmt.Errorf("home: icon of %s: %w", pkg, err)
	}
	return png, label, nil
}

func ask(ctx context.Context, r apps.Runner, cmd string) (string, error) {
	out, err := shell(ctx, r, cmd)
	if err != nil {
		return "", err
	}
	_, data, ok := strings.Cut(out, `, data="`)
	data = strings.TrimRight(data, " \r\n")
	if !ok || !strings.HasSuffix(data, `"`) {
		return "", ErrSilent
	}
	return strings.TrimSuffix(data, `"`), nil
}
