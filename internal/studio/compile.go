package studio

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"
)

const (
	globalName = "__molo_script"
	namespace  = "molo"
	entry      = "main.ts"
)

type Diagnostic struct {
	Level   string `json:"level" enum:"error,warning"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Message string `json:"message"`
}

const (
	LevelError   = "error"
	LevelWarning = "warning"
)

func hasErrors(ds []Diagnostic) bool {
	return slices.ContainsFunc(ds, func(d Diagnostic) bool { return d.Level == LevelError })
}

// Library returns the files of another script at the current HEAD and the
// hash of its directory, which lock.json pins.
type Library func(slug string) (files map[string]string, hash string, err error)

type bundle struct {
	js   string
	lock map[string]string
}

// compile bundles scripts/<slug>/main.ts with its relative imports and the
// @scripts/<slug> libraries into one IIFE for goja.
func compile(slug string, files map[string]string, lib Library) (bundle, []Diagnostic) {
	sources := map[string]map[string]string{slug: files}
	lock := map[string]string{}
	var (
		mu     sync.Mutex
		libErr error
	)
	plugin := api.Plugin{Name: "molo", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if args.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{Path: slug + "/" + entry, Namespace: namespace}, nil
			}
			mu.Lock()
			defer mu.Unlock()
			from, file, _ := strings.Cut(args.Importer, "/")
			if target, ok := strings.CutPrefix(args.Path, "@scripts/"); ok {
				if !slugRe.MatchString(target) {
					return api.OnResolveResult{}, fmt.Errorf("%q is not a script slug", target)
				}
				if target == slug {
					return api.OnResolveResult{}, errors.New("a script cannot import itself")
				}
				if _, ok := sources[target]; !ok {
					libFiles, hash, err := lib(target)
					if err != nil {
						libErr = err
						return api.OnResolveResult{}, err
					}
					sources[target] = libFiles
					lock[target] = hash
				}
				return api.OnResolveResult{Path: target + "/" + entry, Namespace: namespace}, nil
			}
			if !strings.HasPrefix(args.Path, "./") && !strings.HasPrefix(args.Path, "../") {
				return api.OnResolveResult{}, fmt.Errorf("cannot import %q: only ./relative files and @scripts/<slug> work; there are no npm packages, fs or network", args.Path)
			}
			p := path.Join(path.Dir(file), args.Path)
			if p == ".." || strings.HasPrefix(p, "../") {
				return api.OnResolveResult{}, fmt.Errorf("%q leaves the script's folder; import other scripts as @scripts/<slug>", args.Path)
			}
			for _, cand := range []string{p, p + ".ts", p + "/index.ts"} {
				if _, ok := sources[from][cand]; ok {
					return api.OnResolveResult{Path: from + "/" + cand, Namespace: namespace}, nil
				}
			}
			return api.OnResolveResult{}, fmt.Errorf("no file %s in script %s", p, from)
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: namespace}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			s, file, _ := strings.Cut(args.Path, "/")
			mu.Lock()
			src, ok := sources[s][file]
			mu.Unlock()
			if !ok {
				return api.OnLoadResult{}, fmt.Errorf("no file %s", args.Path)
			}
			return api.OnLoadResult{Contents: &src, Loader: api.LoaderTS}, nil
		})
	}}
	res := api.Build(api.BuildOptions{
		EntryPoints: []string{entry},
		Bundle:      true,
		Write:       false,
		Format:      api.FormatIIFE,
		GlobalName:  globalName,
		Target:      api.ES2017,
		Platform:    api.PlatformNeutral,
		Sourcemap:   api.SourceMapInline,
		Charset:     api.CharsetUTF8,
		LogLevel:    api.LogLevelSilent,
		Plugins:     []api.Plugin{plugin},
	})
	var ds []Diagnostic
	for _, m := range res.Errors {
		ds = append(ds, fromESBuild(LevelError, "compile", m))
	}
	for _, m := range res.Warnings {
		ds = append(ds, fromESBuild(LevelWarning, "compile", m))
	}
	if libErr != nil && len(ds) == 0 {
		ds = append(ds, Diagnostic{Level: LevelError, Rule: "compile", Message: libErr.Error()})
	}
	if hasErrors(ds) || len(res.OutputFiles) == 0 {
		return bundle{}, ds
	}
	return bundle{js: string(res.OutputFiles[0].Contents), lock: lock}, ds
}

func fromESBuild(level, rule string, m api.Message) Diagnostic {
	d := Diagnostic{Level: level, Rule: rule, Message: m.Text}
	if m.Location != nil {
		_, file, _ := strings.Cut(m.Location.File, "/")
		d.File, d.Line, d.Column = file, m.Location.Line, m.Location.Column+1
	}
	return d
}

// transform strips the types of one file into CommonJS for the linter, with
// an inline source map back to the TypeScript.
func transform(file, src string) (string, []Diagnostic) {
	res := api.Transform(src, api.TransformOptions{
		Loader:     api.LoaderTS,
		Format:     api.FormatCommonJS,
		Target:     api.ES2017,
		Sourcemap:  api.SourceMapInline,
		Sourcefile: file,
		LogLevel:   api.LogLevelSilent,
	})
	var ds []Diagnostic
	for _, m := range res.Errors {
		d := fromESBuild(LevelError, "syntax", m)
		d.File = file
		ds = append(ds, d)
	}
	return string(res.Code), ds
}
