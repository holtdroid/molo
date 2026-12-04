package home

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/apps"
)

// Task is an app task running on the device, top first.
type LauncherTask struct {
	ID      int    `json:"id"`
	Package string `json:"package"`
	Label   string `json:"label"`
	Visible bool   `json:"visible,omitempty"`
}

// State is what is in front on the device and which app tasks run.
type LauncherState struct {
	Foreground string         `json:"foreground,omitempty" doc:"package of the activity in front"`
	Home       bool           `json:"home" doc:"Molo Home or the stock launcher is in front: the panel shows its home screen"`
	Tasks      []LauncherTask `json:"tasks"`
}

const stateCmd = "am stack list"

var (
	taskRe   = regexp.MustCompile(`^\s*taskId=(\d+): ([A-Za-z0-9_.]+)/\S+ .*visible=(true|false)(?: topActivity=ComponentInfo\{([A-Za-z0-9_.]+)/)?`)
	typeRe   = regexp.MustCompile(`mActivityType=([a-z]+)`)
	launchRe = regexp.MustCompile(`^\s+([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)/\S+$`)
)

// ReadState asks the device what is in front and which tasks run.
func ReadState(ctx context.Context, r apps.Runner) (LauncherState, error) {
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: stateCmd, TimeoutMS: 10000})
	if err != nil {
		return LauncherState{}, err
	}
	if res.ExitCode != 0 {
		return LauncherState{}, &apps.Failure{Msg: "reading the device's tasks (exit " + strconv.Itoa(res.ExitCode) + "): " + lastLine(res.Output)}
	}
	return ParseState(res.Output), nil
}

// ParseState reads `am stack list`: root tasks top first, so the top
// activity of the first visible task is in front. Home and system root tasks
// are left out of Tasks.
func ParseState(out string) LauncherState {
	st := LauncherState{Tasks: []LauncherTask{}}
	kind := ""
	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "RootTask ") {
			kind = ""
			continue
		}
		if m := typeRe.FindStringSubmatch(line); m != nil && kind == "" {
			kind = m[1]
		}
		m := taskRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		visible := m[3] == "true"
		if visible && st.Foreground == "" {
			st.Foreground = cmp.Or(m[4], m[2])
			st.Home = kind == "home" || Hidden(st.Foreground)
		}
		if kind != "standard" || Hidden(m[2]) {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		st.Tasks = append(st.Tasks, LauncherTask{ID: id, Package: m[2], Visible: visible})
	}
	return st
}

// CloseTask removes the task from the device: it leaves recents and its
// process ends when nothing else of the app runs.
func CloseTask(ctx context.Context, r apps.Runner, id int) error {
	_, err := shell(ctx, r, "am stack remove "+strconv.Itoa(id))
	return err
}

const launchablesCmd = "cmd package query-activities --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER"

// Launchables lists the packages with a launcher activity, system ones
// included.
func Launchables(ctx context.Context, r apps.Runner) ([]string, error) {
	out, err := shell(ctx, r, launchablesCmd)
	if err != nil {
		return nil, err
	}
	return ParseLaunchables(out), nil
}

// ParseLaunchables reads `cmd package query-activities` output: one
// package/activity per activity, indented.
func ParseLaunchables(out string) []string {
	seen := map[string]bool{}
	list := []string{}
	for line := range strings.Lines(out) {
		m := launchRe.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil || seen[m[1]] || Hidden(m[1]) {
			continue
		}
		seen[m[1]] = true
		list = append(list, m[1])
	}
	return list
}
