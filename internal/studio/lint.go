package studio

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"

	"github.com/holtdroid/molo/internal/scripthost"
)

const minWhy = 12

var (
	nonIdempotentRe = regexp.MustCompile(`//\s*molo:non-idempotent\s+\S`)
	runExportRe     = regexp.MustCompile(`(?m)^\s*export\s+(async\s+)?function\s+run\s*\(|^\s*export\s+const\s+run\s*=`)
	runLineRe       = regexp.MustCompile(`(?m)^\s*export\s+(async\s+)?function\s+run\b|^\s*export\s+const\s+run\b`)
)

type linted struct {
	diags  []Diagnostic
	meta   map[string]any
	stages []string
}

// lint checks one TypeScript file against the working rules of
// docs/agent-platform.md §5.2; for main.ts it also reads meta.
func lint(name, src string) linted {
	var out linted
	js, ds := transform(name, src)
	if len(ds) > 0 {
		out.diags = ds
		return out
	}
	prog, err := parser.ParseFile(nil, name, js, 0, parser.WithSourceMapLoader(func(string) ([]byte, error) {
		return nil, errors.New("no external source maps")
	}))
	if err != nil {
		out.diags = append(out.diags, Diagnostic{Level: LevelError, File: name, Rule: "syntax", Message: err.Error()})
		return out
	}
	l := &linter{name: name, src: src, lines: strings.Split(src, "\n"), prog: prog, mutating: scripthost.Mutating()}
	l.run()
	out.diags, out.stages = l.diags, l.stages
	if name == entry {
		out.meta = l.meta
		l.entryChecks()
		out.diags = l.diags
	}
	return out
}

type linter struct {
	name     string
	src      string
	lines    []string
	prog     *ast.Program
	mutating []string
	diags    []Diagnostic
	meta     map[string]any
	stages   []string
}

func (l *linter) pos(idx file.Idx) (int, int) {
	p := l.prog.File.Position(int(idx) - l.prog.File.Base())
	return p.Line, p.Column
}

func (l *linter) report(level, rule string, at file.Idx, format string, args ...any) {
	line, col := l.pos(at)
	l.diags = append(l.diags, Diagnostic{Level: level, File: l.name, Line: line, Column: col, Rule: rule, Message: fmt.Sprintf(format, args...)})
}

func (l *linter) run() {
	acts := map[ast.Node]bool{}
	walk(l.prog, nil, func(n ast.Node, _ []ast.Node) {
		switch n := n.(type) {
		case *ast.CallExpression:
			if id, ok := n.Callee.(*ast.Identifier); ok && (id.Name == "eval" || id.Name == "Function") {
				l.report(LevelError, "no-eval", n.Idx0(), "%s is not available to scripts", id.Name)
			}
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "step" {
				if act := l.step(n); act != nil {
					acts[act] = true
				}
			}
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "stage" {
				l.stage(n)
			}
		case *ast.NewExpression:
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "Function" {
				l.report(LevelError, "no-eval", n.Idx0(), "Function is not available to scripts")
			}
		}
	})
	for _, st := range l.prog.Body {
		switch st := st.(type) {
		case *ast.LexicalDeclaration:
			for _, b := range st.List {
				l.readMeta(b)
			}
		case *ast.VariableStatement:
			for _, b := range st.List {
				l.readMeta(b)
			}
		}
	}
	walk(l.prog, nil, func(n ast.Node, stack []ast.Node) {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		name := l.mutatingCall(call)
		if name == "" {
			return
		}
		if !slices.ContainsFunc(stack, func(a ast.Node) bool { return acts[a] }) {
			l.report(LevelError, "mutation-outside-step", call.Idx0(), "%s changes the device: call it inside step({why, done, act, verify}).act", name)
		}
	})
	l.cameraOff()
	l.agentNeeds()
}

// agentNeeds asks for "agent" in meta.needs where the script calls agent.*,
// and for "screen" where it gives the agent a task on a device.
func (l *linter) agentNeeds() {
	needs, _ := l.meta["needs"].([]any)
	has := func(c string) bool { return slices.Contains(needs, any(c)) }
	walk(l.prog, nil, func(n ast.Node, _ []ast.Node) {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		name := dotted(call.Callee)
		if !strings.HasPrefix(name, "agent.") {
			return
		}
		if !has("agent") {
			l.report(LevelError, "agent", call.Idx0(), `%s needs "agent" in meta.needs`, name)
		} else if name == "agent.task" && !has("screen") {
			l.report(LevelError, "agent", call.Idx0(), `agent.task needs "screen" in meta.needs: the agent has to see the device`)
		}
	})
}

// cameraOff warns when camera.feed has no camera.off() in a finally block.
func (l *linter) cameraOff() {
	var feed ast.Node
	finals := map[ast.Node]bool{}
	walk(l.prog, nil, func(n ast.Node, _ []ast.Node) {
		switch n := n.(type) {
		case *ast.TryStatement:
			if n.Finally != nil {
				finals[n.Finally] = true
			}
		case *ast.CallExpression:
			if feed == nil && dotted(n.Callee) == "camera.feed" {
				feed = n
			}
		}
	})
	if feed == nil {
		return
	}
	off := false
	walk(l.prog, nil, func(n ast.Node, stack []ast.Node) {
		if c, ok := n.(*ast.CallExpression); ok && dotted(c.Callee) == "camera.off" && slices.ContainsFunc(stack, func(a ast.Node) bool { return finals[a] }) {
			off = true
		}
	})
	if !off {
		l.report(LevelWarning, "camera-off", feed.Idx0(), "camera.feed keeps showing the picture: call camera.off() in a finally block")
	}
}

func (l *linter) readMeta(b *ast.Binding) {
	id, ok := b.Target.(*ast.Identifier)
	if !ok || id.Name != "meta" || l.meta != nil {
		return
	}
	obj, ok := b.Initializer.(*ast.ObjectLiteral)
	if !ok {
		l.report(LevelError, "meta", id.Idx0(), "meta must be an object literal")
		return
	}
	v, _ := literal(obj).(map[string]any)
	l.meta = v
}

func (l *linter) mutatingCall(call *ast.CallExpression) string {
	name := dotted(call.Callee)
	if slices.Contains(l.mutating, name) {
		return name
	}
	return ""
}

// step checks one step({...}) call and returns its act function.
func (l *linter) step(call *ast.CallExpression) ast.Node {
	if len(call.ArgumentList) != 1 {
		l.report(LevelError, "step", call.Idx0(), "step takes one object: {why, done, act, verify}")
		return nil
	}
	obj, ok := call.ArgumentList[0].(*ast.ObjectLiteral)
	if !ok {
		l.report(LevelError, "step", call.Idx0(), "step takes an object literal {why, done, act, verify} so the rules can be checked")
		return nil
	}
	props := map[string]ast.Expression{}
	for _, p := range obj.Value {
		switch p := p.(type) {
		case *ast.PropertyKeyed:
			if k := keyName(p.Key); k != "" {
				props[k] = p.Value
			}
		case *ast.PropertyShort:
			props[string(p.Name.Name)] = &p.Name
		}
	}
	why, hasWhy := props["why"]
	switch text, ok := staticText(why); {
	case !hasWhy:
		l.report(LevelError, "step-why", call.Idx0(), "every step needs why: what it does and why, in plain words")
	case !ok:
		l.report(LevelError, "step-why", why.Idx0(), "why must be a string or template literal")
	case utf8.RuneCountInString(strings.TrimSpace(text)) < minWhy:
		l.report(LevelError, "step-why", why.Idx0(), "why %q is too short: at least %d characters that explain the step", text, minWhy)
	}
	act, ok := props["act"]
	if !ok {
		l.report(LevelError, "step-act", call.Idx0(), "every step needs act()")
		return nil
	}
	mutates := false
	walk(act, nil, func(n ast.Node, _ []ast.Node) {
		if c, ok := n.(*ast.CallExpression); ok && l.mutatingCall(c) != "" {
			mutates = true
		}
	})
	if !mutates {
		return act
	}
	if _, ok := props["verify"]; !ok {
		l.report(LevelError, "step-verify", call.Idx0(), "this step changes the device: add verify() that checks the result")
	}
	if _, ok := props["done"]; !ok && !l.markedNonIdempotent(call) {
		l.report(LevelError, "step-done", call.Idx0(), "this step changes the device: add done() so a rerun skips it, or mark it // molo:non-idempotent <reason>")
	}
	return act
}

func (l *linter) stage(call *ast.CallExpression) {
	var slug string
	if len(call.ArgumentList) > 0 {
		if lit, ok := call.ArgumentList[0].(*ast.StringLiteral); ok {
			slug = string(lit.Value)
		}
	}
	switch {
	case len(call.ArgumentList) == 0 || len(call.ArgumentList) > 2:
		l.report(LevelError, "stage", call.Idx0(), `stage takes a script's slug and its params: stage("gm-login", {phone})`)
	case slug == "":
		l.report(LevelError, "stage", call.Idx0(), "stage takes the slug as a string literal, so that cycles are checked at save")
	case !slugRe.MatchString(slug):
		l.report(LevelError, "stage", call.Idx0(), "stage(%q): not a script slug", slug)
	case !slices.Contains(l.stages, slug):
		l.stages = append(l.stages, slug)
	}
}

func (l *linter) markedNonIdempotent(call *ast.CallExpression) bool {
	first, _ := l.pos(call.Idx0())
	last, _ := l.pos(call.Idx1() - 1)
	for i := max(first-2, 0); i < min(last, len(l.lines)); i++ {
		if nonIdempotentRe.MatchString(l.lines[i]) {
			return true
		}
	}
	return false
}

func (l *linter) entryChecks() {
	if !runExportRe.MatchString(l.src) {
		l.diags = append(l.diags, Diagnostic{Level: LevelError, File: l.name, Rule: "run", Message: "main.ts must export async function run(params)"})
	} else if loc := runLineRe.FindStringIndex(l.src); loc != nil {
		line := strings.Count(l.src[:loc[0]], "\n")
		for line < len(l.lines) && strings.TrimSpace(l.lines[line]) == "" {
			line++
		}
		if !commentAbove(l.lines, line) {
			l.diags = append(l.diags, Diagnostic{Level: LevelWarning, File: l.name, Line: line + 1, Rule: "comments", Message: "add a comment above run: what the script does and when it is safe to rerun"})
		}
	}
	if l.meta == nil {
		l.diags = append(l.diags, Diagnostic{Level: LevelError, File: l.name, Rule: "meta", Message: "main.ts must export const meta = {name, description?, icon?, needs?, vars?, secrets?} satisfies Meta"})
		return
	}
	l.declaredNames()
}

var nameCalls = map[string]string{"vars.get": "vars", "secret": "secrets", "login.info": "secrets", "login.fill": "secrets", "login.totp": "secrets"}

func (l *linter) declaredNames() {
	walk(l.prog, nil, func(n ast.Node, _ []ast.Node) {
		call, ok := n.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) == 0 {
			return
		}
		fn := dotted(call.Callee)
		key, ok := nameCalls[fn]
		if !ok {
			return
		}
		lit, ok := call.ArgumentList[0].(*ast.StringLiteral)
		if !ok {
			return
		}
		list, _ := l.meta[key].([]any)
		if !slices.Contains(list, any(string(lit.Value))) {
			l.report(LevelError, "meta-"+key, call.Idx0(), "%s(%q): add %q to meta.%s", fn, lit.Value, lit.Value, key)
		}
	})
}

func commentAbove(lines []string, i int) bool {
	for j := i - 1; j >= 0; j-- {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			continue
		}
		return strings.HasPrefix(t, "//") || strings.HasSuffix(t, "*/")
	}
	return false
}

// commentRatio warns about long files with almost no comments.
func commentRatio(name, src string) []Diagnostic {
	code, comments := 0, 0
	inBlock := false
	for line := range strings.SplitSeq(src, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			continue
		case inBlock:
			comments++
			inBlock = !strings.Contains(t, "*/")
		case strings.HasPrefix(t, "//"):
			comments++
		case strings.HasPrefix(t, "/*"):
			comments++
			inBlock = !strings.Contains(t, "*/")
		case strings.Contains(t, "//"):
			comments++
			code++
		default:
			code++
		}
	}
	total := code + comments
	if total > 40 && comments*20 < total {
		return []Diagnostic{{Level: LevelWarning, File: name, Rule: "comments", Message: fmt.Sprintf("%d of %d lines are comments; explain the steps for the owner (at least 5%%)", comments, total)}}
	}
	return nil
}

func keyName(e ast.Expression) string {
	switch k := e.(type) {
	case *ast.StringLiteral:
		return string(k.Value)
	case *ast.Identifier:
		return string(k.Name)
	}
	return ""
}

func dotted(e ast.Expression) string {
	switch e := e.(type) {
	case *ast.Identifier:
		return string(e.Name)
	case *ast.DotExpression:
		left := dotted(e.Left)
		if left == "" {
			return ""
		}
		return left + "." + string(e.Identifier.Name)
	case *ast.BracketExpression:
		left := dotted(e.Left)
		if s, ok := e.Member.(*ast.StringLiteral); ok && left != "" {
			return left + "." + string(s.Value)
		}
	}
	return ""
}

func staticText(e ast.Expression) (string, bool) {
	switch e := e.(type) {
	case *ast.StringLiteral:
		return string(e.Value), true
	case *ast.TemplateLiteral:
		var b strings.Builder
		for i, el := range e.Elements {
			b.WriteString(string(el.Parsed))
			if i < len(e.Expressions) {
				b.WriteString("…")
			}
		}
		return b.String(), true
	case *ast.BinaryExpression:
		if e.Operator != token.PLUS {
			return "", false
		}
		left, okL := staticText(e.Left)
		right, okR := staticText(e.Right)
		if !okL && !okR {
			return "", false
		}
		return cmp.Or(left, "…") + cmp.Or(right, "…"), true
	}
	return "", false
}

func literal(e ast.Expression) any {
	switch e := e.(type) {
	case *ast.StringLiteral:
		return string(e.Value)
	case *ast.TemplateLiteral:
		if len(e.Expressions) == 0 && len(e.Elements) == 1 {
			return string(e.Elements[0].Parsed)
		}
	case *ast.NumberLiteral:
		switch v := e.Value.(type) {
		case int64:
			return float64(v)
		case float64:
			return v
		}
	case *ast.BooleanLiteral:
		return e.Value
	case *ast.ArrayLiteral:
		out := []any{}
		for _, v := range e.Value {
			out = append(out, literal(v))
		}
		return out
	case *ast.ObjectLiteral:
		out := map[string]any{}
		for _, p := range e.Value {
			if kp, ok := p.(*ast.PropertyKeyed); ok && !kp.Computed {
				if k := keyName(kp.Key); k != "" {
					out[k] = literal(kp.Value)
				}
			}
		}
		return out
	}
	return nil
}

var nodeType = reflect.TypeFor[ast.Node]()

// walk visits every AST node under n, depth first, with its ancestors.
func walk(n any, stack []ast.Node, visit func(ast.Node, []ast.Node)) {
	walkValue(reflect.ValueOf(n), stack, visit)
}

func walkValue(v reflect.Value, stack []ast.Node, visit func(ast.Node, []ast.Node)) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			walkValue(v.Elem(), stack, visit)
		}
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if v.Type() == reflect.TypeFor[*file.File]() {
			return
		}
		if v.Type().Implements(nodeType) {
			n := v.Interface().(ast.Node)
			visit(n, stack)
			stack = append(stack, n)
		}
		walkValue(v.Elem(), stack, visit)
	case reflect.Slice:
		for i := range v.Len() {
			walkValue(v.Index(i), stack, visit)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if !t.Field(i).IsExported() || t.Field(i).Name == "DeclarationList" {
				continue
			}
			f := v.Field(i)
			if f.Kind() == reflect.Struct && f.CanAddr() && f.Addr().Type().Implements(nodeType) {
				walkValue(f.Addr(), stack, visit)
				continue
			}
			walkValue(f, stack, visit)
		}
	}
}
