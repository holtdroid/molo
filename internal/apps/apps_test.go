package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

func TestValid(t *testing.T) {
	tests := []struct {
		pkg string
		ok  bool
	}{
		{"com.example.app", true},
		{"com.android.settings", true},
		{"a.b", true},
		{"org.example_1.App2", true},
		{"", false},
		{"settings", false},
		{"1com.example", false},
		{"com..example", false},
		{"com.example.", false},
		{"com.example;reboot", false},
		{"com.example app", false},
		{"com.example$(id)", false},
		{"com.example\nrm", false},
		{"-p.com", false},
		{"a." + strings.Repeat("b", 255), false},
	}
	for _, tt := range tests {
		err := Valid(tt.pkg)
		if (err == nil) != tt.ok {
			t.Errorf("Valid(%q) = %v, want ok=%v", tt.pkg, err, tt.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("Valid(%q) = %v, not ErrInvalid", tt.pkg, err)
		}
	}
}

func TestParseList(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want []App
	}{
		{"empty", "", []App{}},
		{"plain", "package:com.b\npackage:com.a\n", []App{{Package: "com.a"}, {Package: "com.b"}}},
		{"versions", "package:com.example.app versionCode:4210\r\npackage:org.notes versionCode:7\n", []App{{"com.example.app", 4210}, {"org.notes", 7}}},
		{"junk and duplicates", "WARNING: linker\npackage:\npackage:bad name\npackage:com.a\npackage:com.a versionCode:2\n", []App{{Package: "com.a"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseList(tt.out); !slices.Equal(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLaunchResult(t *testing.T) {
	if got := LaunchCmd("com.android.settings"); !strings.Contains(got, "--pct-syskeys 0") || !strings.HasSuffix(got, "-p com.android.settings -c android.intent.category.LAUNCHER 1") {
		t.Fatalf("LaunchCmd = %q", got)
	}
	tests := []struct {
		name string
		res  contract.ADBRunResult
		want string
	}{
		{"injected", contract.ADBRunResult{Output: "args: [...]\nEvents injected: 1\n"}, ""},
		{"not installed", contract.ADBRunResult{Output: "** No activities found to run, monkey aborted.", ExitCode: 252}, "not installed"},
		{"aborted", contract.ADBRunResult{Output: "data=\"x\"\n** SYS_KEYS has no physical keys but with factor 2.0%.", ExitCode: 251}, "monkey exit 251): ** SYS_KEYS has no physical keys"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := LaunchResult("com.example.app", tt.res)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var f *Failure
			if !errors.As(err, &f) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want a Failure with %q", err, tt.want)
			}
		})
	}
}

type runner struct {
	cmds []string
	res  contract.ADBRunResult
	err  error
}

func (r *runner) ADBRun(_ context.Context, in contract.ADBRunRequest) (contract.ADBRunResult, error) {
	r.cmds = append(r.cmds, in.Cmd)
	return r.res, r.err
}

func TestCommands(t *testing.T) {
	tests := []struct {
		name    string
		run     func(context.Context, Runner, string) error
		pkg     string
		res     contract.ADBRunResult
		wantCmd string
		wantErr string
	}{
		{"stop", Stop, "com.example.app", contract.ADBRunResult{}, "am force-stop com.example.app", ""},
		{"stop fails", Stop, "com.example.app", contract.ADBRunResult{ExitCode: 1, Output: "boom"}, "am force-stop com.example.app", "boom"},
		{"uninstall", Uninstall, "com.example.app", contract.ADBRunResult{Output: "Success\n"}, "pm uninstall com.example.app", ""},
		{"uninstall unknown", Uninstall, "com.example.app", contract.ADBRunResult{Output: "Failure [DELETE_FAILED_INTERNAL_ERROR]\n", ExitCode: 1}, "pm uninstall com.example.app", "DELETE_FAILED_INTERNAL_ERROR"},
		{"launch", Launch, "com.example.app", contract.ADBRunResult{Output: "Events injected: 1"}, LaunchCmd("com.example.app"), ""},
		{"bad package never runs", Uninstall, "com.example; reboot", contract.ADBRunResult{}, "", "not a package name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &runner{res: tt.res}
			err := tt.run(context.Background(), r, tt.pkg)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantCmd == "" && len(r.cmds) != 0 || tt.wantCmd != "" && (len(r.cmds) != 1 || r.cmds[0] != tt.wantCmd) {
				t.Fatalf("cmds = %q, want %q", r.cmds, tt.wantCmd)
			}
		})
	}
}

func TestList(t *testing.T) {
	r := &runner{res: contract.ADBRunResult{Output: "package:com.example.app versionCode:3\n"}}
	got, err := List(context.Background(), r)
	if err != nil || !slices.Equal(got, []App{{"com.example.app", 3}}) || r.cmds[0] != listCmd {
		t.Fatalf("got %+v, %v, cmds %q", got, err, r.cmds)
	}
	r = &runner{res: contract.ADBRunResult{ExitCode: 1, Output: "cmd: Can't find service: package"}}
	if _, err := List(context.Background(), r); err == nil || !strings.Contains(err.Error(), "Can't find service") {
		t.Fatalf("err = %v", err)
	}
}

func TestUploads(t *testing.T) {
	build, err := os.ReadFile("testdata/vectoricon.apk")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	left := filepath.Join(dir, "upload-old.apk")
	keep := filepath.Join(dir, "molo.db")
	for _, p := range []string{left, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u, err := NewUploads(dir, int64(len(build)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal("a leftover upload survived")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("NewUploads removed a file that isn't an upload")
	}
	tests := []struct {
		name string
		body []byte
		want error
	}{
		{"build", build, nil},
		{"too large", append(slices.Clone(build), 0), ErrTooLarge},
		{"empty", nil, ErrInvalid},
		{"not a build", []byte("PK\x03\x04 hello"), ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			up, err := u.Save(strings.NewReader(string(tt.body)))
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if err != nil {
				return
			}
			if up.Meta.Package != "com.example.vectoricon" || up.Size != int64(len(build)) || len(up.Icon) == 0 {
				t.Fatalf("upload %+v", up)
			}
			u.Remove(up)
			if _, err := os.Stat(up.Path); !os.IsNotExist(err) {
				t.Fatal("Remove left the file")
			}
		})
	}
	files, _ := filepath.Glob(filepath.Join(dir, uploadPattern))
	if len(files) != 0 {
		t.Fatalf("uploads left behind: %v", files)
	}
}
