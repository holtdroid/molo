package scripthost

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	DefaultTimeout  = 5 * time.Minute
	MaxTimeout      = 15 * time.Minute
	DefaultMaxCalls = 2000
	DefaultMaxRSS   = 128 << 20
	maxStderr       = 8 << 10
	maxMessage      = 1 << 20
)

// Backend answers the host's calls: log, step.begin, step.end, device.*.
type Backend interface {
	Call(ctx context.Context, method string, params json.RawMessage) (any, error)
}

type Options struct {
	Command  func(ctx context.Context) *exec.Cmd
	Bundle   string
	Params   json.RawMessage
	Timeout  time.Duration
	Grace    time.Duration
	MaxCalls int
	MaxRSS   int64
	Poll     time.Duration
	Backend  Backend
}

type Result struct {
	Value  json.RawMessage `json:"value,omitempty"`
	Error  string          `json:"error,omitempty"`
	Reason string          `json:"reason,omitempty"`
}

// SelfCommand starts this binary as `molo script-host` with an empty
// environment, so nothing the server was given reaches the script.
func SelfCommand() (func(context.Context) *exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, self, "script-host", "--log-format", "text")
		cmd.Env = []string{"GOMAXPROCS=2", fmt.Sprintf("GOMEMLIMIT=%dMiB", MemoryLimit>>20)}
		return cmd
	}, nil
}

// Run executes the bundle in a fresh host process and serves its calls until
// it finishes, runs out of time or memory, or makes too many calls.
func Run(ctx context.Context, o Options) Result {
	o.Timeout = min(cmp.Or(o.Timeout, DefaultTimeout), MaxTimeout)
	o.Grace = cmp.Or(o.Grace, 3*time.Second)
	o.MaxCalls = cmp.Or(o.MaxCalls, DefaultMaxCalls)
	o.MaxRSS = cmp.Or(o.MaxRSS, DefaultMaxRSS)
	o.Poll = cmp.Or(o.Poll, 200*time.Millisecond)

	callCtx, cancelCalls := context.WithTimeout(ctx, o.Timeout)
	defer cancelCalls()
	killCtx, cancelKill := context.WithTimeout(ctx, o.Timeout+o.Grace)
	defer cancelKill()

	cmd := o.Command(killCtx)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{Error: err.Error(), Reason: ReasonCrashed}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Error: err.Error(), Reason: ReasonCrashed}
	}
	stderr := &capped{max: maxStderr}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return Result{Error: "starting the script host: " + err.Error(), Reason: ReasonCrashed}
	}

	var (
		mu     sync.Mutex
		killed string
	)
	kill := func(reason string) {
		mu.Lock()
		if killed == "" {
			killed = reason
		}
		mu.Unlock()
		_ = cmd.Process.Kill()
	}
	finished := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		select {
		case <-killCtx.Done():
			if ctx.Err() != nil {
				kill(ReasonCanceled)
			} else {
				kill(ReasonTimeout)
			}
		case <-finished:
		}
	})
	wg.Go(func() {
		t := time.NewTicker(o.Poll)
		defer t.Stop()
		for {
			select {
			case <-finished:
				return
			case <-t.C:
				if n, ok := rss(cmd.Process.Pid); ok && n > o.MaxRSS {
					kill(ReasonMemoryLimit)
					return
				}
			}
		}
	})

	res := serve(callCtx, o, stdin, stdout, kill)
	_ = stdin.Close()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-waited:
	case <-time.After(o.Grace):
		kill(ReasonCrashed)
		waitErr = <-waited
	}
	close(finished)
	wg.Wait()

	mu.Lock()
	reason := killed
	mu.Unlock()
	if reason == "" && killCtx.Err() != nil {
		reason = ReasonTimeout
		if ctx.Err() != nil {
			reason = ReasonCanceled
		}
	}
	switch {
	case reason != "" && (res.Reason == "" || res.Reason == ReasonCrashed):
		res = Result{Reason: reason, Error: reasonText(reason, o)}
	case res.Reason == ReasonCrashed:
		msg := strings.TrimSpace(stderr.String())
		if waitErr != nil {
			msg = strings.TrimSpace(waitErr.Error() + "\n" + msg)
		}
		res.Error = strings.TrimSpace(res.Error + ": " + msg)
	}
	return res
}

func serve(ctx context.Context, o Options, stdin io.Writer, stdout io.Reader, kill func(string)) Result {
	enc := json.NewEncoder(stdin)
	rd := bufio.NewReader(stdout)
	start, _ := json.Marshal(Start{Bundle: o.Bundle, Params: o.Params, TimeoutMS: o.Timeout.Milliseconds()})
	if err := enc.Encode(Message{Method: "start", Params: start}); err != nil {
		return Result{Error: "sending the script: " + err.Error(), Reason: ReasonCrashed}
	}
	calls := 0
	for {
		line, err := readLine(rd)
		if errors.Is(err, errTooLong) {
			kill("")
			return Result{Error: fmt.Sprintf("the script host sent a message over %d KiB", maxMessage>>10), Reason: ReasonCrashed}
		}
		var m Message
		if err != nil || json.Unmarshal(line, &m) != nil {
			return Result{Error: "the script host exited", Reason: ReasonCrashed}
		}
		if m.Method == "done" {
			return Result{Value: m.Result, Error: m.Error, Reason: cmp.Or(m.Reason, reasonIf(m.Error))}
		}
		calls++
		if calls > o.MaxCalls {
			kill(ReasonStepLimit)
			return Result{Reason: ReasonStepLimit, Error: reasonText(ReasonStepLimit, o)}
		}
		reply := Message{ID: m.ID}
		v, err := o.Backend.Call(ctx, m.Method, m.Params)
		if err != nil {
			reply.Error = err.Error()
		} else if v != nil {
			data, err := json.Marshal(v)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.Result = data
			}
		}
		if err := enc.Encode(reply); err != nil {
			return Result{Error: "answering the script: " + err.Error(), Reason: ReasonCrashed}
		}
	}
}

var errTooLong = errors.New("message too long")

func readLine(rd *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := rd.ReadSlice('\n')
		if len(line)+len(chunk) > maxMessage {
			return nil, errTooLong
		}
		line = append(line, chunk...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

func reasonIf(errText string) string {
	if errText != "" {
		return ReasonError
	}
	return ""
}

func reasonText(reason string, o Options) string {
	switch reason {
	case ReasonTimeout:
		return fmt.Sprintf("the script ran longer than %s and was stopped", o.Timeout)
	case ReasonMemoryLimit:
		return fmt.Sprintf("the script used more than %d MiB and was stopped", o.MaxRSS>>20)
	case ReasonStepLimit:
		return fmt.Sprintf("the script made more than %d calls and was stopped", o.MaxCalls)
	case ReasonCanceled:
		return "the run was canceled"
	}
	return "the script host crashed"
}

type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}
