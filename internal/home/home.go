// Package home is Molo Home: a stub HOME app that shows the Molo mark and
// answers the server with the apps, their labels and icons,
// installed on every device by the server, and the home screen the panel
// draws over the stream while the stub is in front: the device's launchable
// apps in the owner's sections, and the tasks that run.
package home

import (
	"bytes"
	"context"
	_ "embed"
	"net/http"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/apps"
)

// Package and VersionCode match android/molo-home/AndroidManifest.xml;
// scripts/molo-home.sh builds molo-home.apk from it.
const (
	Package     = "molo.home"
	VersionCode = 3
	homeRole    = "android.app.role.HOME"
)

//go:embed molo-home.apk
var APK []byte

// Installer streams a build into the device behind agentURL; apps.Install in
// production.
type Installer func(ctx context.Context, agentURL string, hc *http.Client, apk *bytes.Reader, size int64) error

func Install(ctx context.Context, agentURL string, hc *http.Client, apk *bytes.Reader, size int64) error {
	return apps.Install(ctx, agentURL, hc, apk, size)
}

// Ensure installs Molo Home when the device lacks it or has an older one and
// makes it the HOME role holder, starting HOME once when that changed so the
// stub replaces the stock launcher on screen. A build signed by another key
// is removed first: the stub keeps no data.
func Ensure(ctx context.Context, r apps.Runner, install Installer, agentURL string) (changed bool, err error) {
	have, err := installedVersion(ctx, r)
	if err != nil {
		return false, err
	}
	if have < VersionCode {
		err := install(ctx, agentURL, nil, bytes.NewReader(APK), int64(len(APK)))
		if err != nil && have > 0 && strings.Contains(err.Error(), "INSTALL_FAILED_UPDATE_INCOMPATIBLE") {
			if err = apps.Uninstall(ctx, r, Package); err == nil {
				err = install(ctx, agentURL, nil, bytes.NewReader(APK), int64(len(APK)))
			}
		}
		if err != nil {
			return false, err
		}
		changed = true
	}
	holders, err := shell(ctx, r, "cmd role get-role-holders --user 0 "+homeRole)
	if err != nil {
		return changed, err
	}
	if strings.TrimSpace(holders) == Package {
		return changed, nil
	}
	if _, err := shell(ctx, r, "cmd role add-role-holder --user 0 "+homeRole+" "+Package+" 0"); err != nil {
		return changed, err
	}
	_, err = shell(ctx, r, "am start -a android.intent.action.MAIN -c android.intent.category.HOME")
	return true, err
}

func installedVersion(ctx context.Context, r apps.Runner) (int64, error) {
	out, err := shell(ctx, r, "pm list packages --show-versioncode "+Package)
	if err != nil {
		return 0, err
	}
	for _, a := range apps.ParseList(out) {
		if a.Package == Package {
			return max(a.VersionCode, 1), nil
		}
	}
	return 0, nil
}

func shell(ctx context.Context, r apps.Runner, cmd string) (string, error) {
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: cmd, TimeoutMS: 15000})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return res.Output, &apps.Failure{Msg: cmd + " (exit " + strconv.Itoa(res.ExitCode) + "): " + lastLine(res.Output)}
	}
	return res.Output, nil
}

func lastLine(out string) string {
	out = strings.TrimSpace(out)
	if i := strings.LastIndexByte(out, '\n'); i >= 0 {
		out = out[i+1:]
	}
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}
