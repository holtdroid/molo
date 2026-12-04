package scripthost

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

const (
	MemoryLimit  = 96 << 20
	maxSleep     = 60 * time.Second
	maxResult    = 64 << 10
	maxError     = 8 << 10
	maxCallStack = 4096
	globalName   = "__molo_script"
)

// Message is one JSON line between the server and the host: a call from the
// host (ID, Method, Params) and its answer (ID, Result or Error); "start"
// from the server and "done" from the host.
type Message struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Reason string          `json:"reason,omitempty"`
}

type Start struct {
	Bundle    string          `json:"bundle"`
	Params    json.RawMessage `json:"params,omitempty"`
	TimeoutMS int64           `json:"timeoutMs"`
}

const (
	ReasonError       = "error"
	ReasonTimeout     = "timeout"
	ReasonMemoryLimit = "memory_limit"
	ReasonStepLimit   = "step_limit"
	ReasonCrashed     = "crashed"
	ReasonCanceled    = "canceled"
)

var errTimeout = errors.New("the script ran out of time")

// Serve is `molo script-host`: it reads one start message, runs the bundle
// and answers with done.
func Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	debug.SetMemoryLimit(MemoryLimit)
	h := &host{dec: json.NewDecoder(in), enc: json.NewEncoder(out)}
	var m Message
	if err := h.dec.Decode(&m); err != nil {
		return fmt.Errorf("script-host: reading start: %w", err)
	}
	var st Start
	if m.Method != "start" || json.Unmarshal(m.Params, &st) != nil {
		return errors.New("script-host: the first message must be start")
	}
	timeout := time.Duration(cmp.Or(st.TimeoutMS, 5*60*1000)) * time.Millisecond
	limitProcess(timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	h.ctx = ctx
	value, reason, err := h.run(st, timeout)
	done := Message{Method: "done", Result: value, Reason: reason}
	if err != nil {
		done.Error = err.Error()
		if len(done.Error) > maxError {
			done.Error = strings.ToValidUTF8(done.Error[:maxError], "") + "…"
		}
	}
	return h.enc.Encode(done)
}

type host struct {
	ctx  context.Context
	dec  *json.Decoder
	enc  *json.Encoder
	next int64
	vm   *goja.Runtime
}

func (h *host) run(st Start, timeout time.Duration) (json.RawMessage, string, error) {
	vm := goja.New()
	h.vm = vm
	vm.SetMaxCallStackSize(maxCallStack)
	timer := time.AfterFunc(timeout, func() { vm.Interrupt(errTimeout) })
	defer timer.Stop()
	if err := vm.Set("__molo_call", h.call); err != nil {
		return nil, ReasonError, err
	}
	if _, err := vm.RunScript("molo:prelude", prelude()); err != nil {
		return nil, ReasonError, fmt.Errorf("prelude: %w", err)
	}
	params := json.RawMessage("{}")
	if len(st.Params) > 0 {
		params = st.Params
	}
	paramsVal, err := h.parse(params)
	if err != nil {
		return nil, ReasonError, fmt.Errorf("params: %w", err)
	}
	if err := vm.GlobalObject().DefineDataProperty("params", paramsVal, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE); err != nil {
		return nil, ReasonError, err
	}
	ast, err := goja.Parse("script.js", st.Bundle, parser.WithSourceMapLoader(func(string) ([]byte, error) {
		return nil, errors.New("external source maps are not loaded")
	}))
	if err != nil {
		return nil, ReasonError, fmt.Errorf("parse: %w", err)
	}
	prog, err := goja.CompileAST(ast, true)
	if err != nil {
		return nil, ReasonError, fmt.Errorf("compile: %w", err)
	}
	if _, err := vm.RunProgram(prog); err != nil {
		return nil, reasonOf(err), describe(err)
	}
	exports := vm.Get(globalName)
	if exports == nil || goja.IsUndefined(exports) {
		return nil, ReasonError, errors.New("the bundle exports nothing")
	}
	runFn, ok := goja.AssertFunction(exports.ToObject(vm).Get("run"))
	if !ok {
		return nil, ReasonError, errors.New("main.ts must export function run")
	}
	v, err := runFn(goja.Undefined(), paramsVal)
	if err != nil {
		return nil, reasonOf(err), describe(err)
	}
	if p, ok := v.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			v = p.Result()
		case goja.PromiseStateRejected:
			return nil, ReasonError, errors.New(errorText(p.Result()))
		default:
			return nil, ReasonError, errors.New("run did not finish: it awaits something that never settles")
		}
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, "", nil
	}
	data, err := json.Marshal(v.Export())
	if err != nil {
		return nil, ReasonError, fmt.Errorf("the result is not JSON: %w", err)
	}
	if len(data) > maxResult {
		return nil, ReasonError, fmt.Errorf("the result has %d bytes, more than %d", len(data), maxResult)
	}
	return data, "", nil
}

func reasonOf(err error) string {
	if _, ok := errors.AsType[*goja.InterruptedError](err); ok || errors.Is(err, errTimeout) {
		return ReasonTimeout
	}
	return ReasonError
}

func describe(err error) error {
	if errors.Is(err, errTimeout) {
		return errTimeout
	}
	if ex, ok := errors.AsType[*goja.Exception](err); ok {
		return errors.New(errorText(ex.Value()))
	}
	if _, ok := errors.AsType[*goja.InterruptedError](err); ok {
		return errTimeout
	}
	return err
}

func errorText(v goja.Value) string {
	if v == nil {
		return "undefined"
	}
	if obj, ok := v.(*goja.Object); ok {
		if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
			return strings.TrimSpace(stack.String())
		}
	}
	return v.String()
}

func (h *host) parse(raw json.RawMessage) (goja.Value, error) {
	parse, _ := goja.AssertFunction(h.vm.Get("JSON").ToObject(h.vm).Get("parse"))
	return parse(goja.Undefined(), h.vm.ToValue(string(raw)))
}

func (h *host) call(method string, arg goja.Value) goja.Value {
	var params json.RawMessage
	if arg != nil && !goja.IsUndefined(arg) {
		data, err := json.Marshal(arg.Export())
		if err != nil {
			panic(h.vm.NewTypeError("arguments of " + method + " are not JSON: " + err.Error()))
		}
		params = data
	}
	if method == "sleep" {
		var p struct{ MS float64 }
		_ = json.Unmarshal(params, &p)
		d := min(max(time.Duration(p.MS)*time.Millisecond, 0), maxSleep)
		select {
		case <-h.ctx.Done():
			panic(h.vm.NewGoError(errTimeout))
		case <-time.After(d):
		}
		return goja.Undefined()
	}
	h.next++
	id := h.next
	if err := h.enc.Encode(Message{ID: id, Method: method, Params: params}); err != nil {
		panic(h.vm.NewGoError(err))
	}
	var m Message
	if err := h.dec.Decode(&m); err != nil {
		panic(h.vm.NewGoError(fmt.Errorf("the server went away: %w", err)))
	}
	if m.ID != id {
		panic(h.vm.NewGoError(fmt.Errorf("answer %d to call %d", m.ID, id)))
	}
	if m.Error != "" {
		panic(h.vm.NewGoError(errors.New(m.Error)))
	}
	if len(m.Result) == 0 {
		return goja.Undefined()
	}
	v, err := h.parse(m.Result)
	if err != nil {
		panic(h.vm.NewGoError(err))
	}
	return v
}
