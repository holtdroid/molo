package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

type Status string

const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "fail"
)

type Result struct {
	Check  string   `json:"check"`
	Status Status   `json:"status"`
	Detail string   `json:"detail"`
	Fix    []string `json:"fix,omitempty"`
}

type Env struct {
	GOOS          string
	GOARCH        string
	ReadFile      func(name string) ([]byte, error)
	Exists        func(name string) bool
	Run           func(ctx context.Context, name string, args ...string) (string, error)
	MountBinder   func() error
	FreeDisk      func(path string) (uint64, error)
	DockerVersion func(ctx context.Context) (string, error)
	Listen        func(ctx context.Context, addr string) error
	Resolve       func(ctx context.Context, host string) error
}

type Options struct {
	Slots int
}

type check func(ctx context.Context, e Env, o Options) Result

var checks = []check{
	checkArch,
	checkVirtualization,
	checkKernel,
	checkBinder,
	checkLoop,
	checkUserfaultfd,
	checkCgroup,
	checkBtrfs,
	checkSteal,
	checkMemory,
	checkSwap,
	checkDisk,
	checkDocker,
	checkPorts,
	checkDNS,
}

func Run(ctx context.Context, e Env, o Options) []Result {
	if o.Slots <= 0 {
		o.Slots = 2
	}
	if e.GOOS != "linux" {
		return []Result{checkArch(ctx, e, o)}
	}
	out := make([]Result, 0, len(checks))
	for _, c := range checks {
		out = append(out, c(ctx, e, o))
	}
	return out
}

func Failed(rs []Result) bool {
	for _, r := range rs {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

func WriteText(w io.Writer, rs []Result) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "CHECK\tSTATUS\tDETAIL")
	for _, r := range rs {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Check, strings.ToUpper(string(r.Status)), r.Detail)
		for _, f := range r.Fix {
			fmt.Fprintf(tw, "\t\t  fix: %s\n", f)
		}
	}
	var fails, warns int
	for _, r := range rs {
		switch r.Status {
		case Fail:
			fails++
		case Warn:
			warns++
		}
	}
	fmt.Fprintf(tw, "\n%d failed, %d warnings\n", fails, warns)
	return tw.Flush()
}

func WriteJSON(w io.Writer, rs []Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		OK      bool     `json:"ok"`
		Results []Result `json:"results"`
	}{!Failed(rs), rs})
}
