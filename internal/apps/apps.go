// Package apps manages the apps installed on a device through its agent:
// listing, launching, stopping and removing them with fixed shell commands,
// and installing uploaded builds over the agent's ADB tunnel.
package apps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
)

var ErrInvalid = errors.New("invalid")

// Failure is a command the device ran and refused, with its reason.
type Failure struct{ Msg string }

func (f *Failure) Error() string { return f.Msg }

func failed(format string, args ...any) error { return &Failure{fmt.Sprintf(format, args...)} }

var packageRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)

// Valid reports whether pkg is a package name that is safe to put into a
// shell command.
func Valid(pkg string) error {
	if len(pkg) > 255 || !packageRe.MatchString(pkg) {
		return fmt.Errorf("%w: %q is not a package name like com.example.app", ErrInvalid, clip(pkg, 80))
	}
	return nil
}

type App struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode,omitempty"`
}

// Runner runs a shell command on the device.
type Runner interface {
	ADBRun(ctx context.Context, in contract.ADBRunRequest) (contract.ADBRunResult, error)
}

const listCmd = "pm list packages -3 --show-versioncode"

// List returns the apps the owner installed, without the system ones.
func List(ctx context.Context, r Runner) ([]App, error) {
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: listCmd, TimeoutMS: 15000})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, failed("listing apps (exit %d): %s", res.ExitCode, lastLine(res.Output))
	}
	return ParseList(res.Output), nil
}

const packagesCmd = "pm list packages"

// Packages lists every installed package, system ones included.
func Packages(ctx context.Context, r Runner) ([]string, error) {
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: packagesCmd, TimeoutMS: 15000})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, failed("listing packages (exit %d): %s", res.ExitCode, lastLine(res.Output))
	}
	list := ParseList(res.Output)
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.Package
	}
	return out, nil
}

// ParseList reads `pm list packages [--show-versioncode]` output.
func ParseList(out string) []App {
	apps := []App{}
	for line := range strings.Lines(out) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "package:")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 || Valid(fields[0]) != nil {
			continue
		}
		a := App{Package: fields[0]}
		for _, f := range fields[1:] {
			if v, ok := strings.CutPrefix(f, "versionCode:"); ok {
				a.VersionCode, _ = strconv.ParseInt(v, 10, 64)
			}
		}
		apps = append(apps, a)
	}
	slices.SortFunc(apps, func(a, b App) int { return cmp.Compare(a.Package, b.Package) })
	return slices.CompactFunc(apps, func(a, b App) bool { return a.Package == b.Package })
}

func LaunchCmd(pkg string) string {
	return "monkey --pct-syskeys 0 -p " + pkg + " -c android.intent.category.LAUNCHER 1"
}

// LaunchResult turns monkey's output into an error.
func LaunchResult(pkg string, res contract.ADBRunResult) error {
	if strings.Contains(res.Output, "No activities found") {
		return failed("%s is not installed or has no launcher activity", pkg)
	}
	if res.ExitCode != 0 {
		return failed("launching %s failed (monkey exit %d): %s", pkg, res.ExitCode, lastLine(res.Output))
	}
	return nil
}

// Launch starts the app's launcher activity.
func Launch(ctx context.Context, r Runner, pkg string) error {
	if err := Valid(pkg); err != nil {
		return err
	}
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: LaunchCmd(pkg), TimeoutMS: 15000})
	if err != nil {
		return err
	}
	return LaunchResult(pkg, res)
}

// Stop force-stops the app.
func Stop(ctx context.Context, r Runner, pkg string) error {
	if err := Valid(pkg); err != nil {
		return err
	}
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: "am force-stop " + pkg, TimeoutMS: 15000})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return failed("stopping %s (exit %d): %s", pkg, res.ExitCode, lastLine(res.Output))
	}
	return nil
}

// Uninstall removes the app together with its data.
func Uninstall(ctx context.Context, r Runner, pkg string) error {
	if err := Valid(pkg); err != nil {
		return err
	}
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: "pm uninstall " + pkg, TimeoutMS: 60000})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 || !strings.Contains(res.Output, "Success") {
		return failed("removing %s: %s", pkg, cmp.Or(lastLine(res.Output), "exit "+strconv.Itoa(res.ExitCode)))
	}
	return nil
}

func lastLine(out string) string {
	last := strings.TrimSpace(out)
	if i := strings.LastIndexByte(last, '\n'); i >= 0 {
		last = strings.TrimSpace(last[i+1:])
	}
	return clip(last, 200)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
