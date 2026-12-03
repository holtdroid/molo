package mcp

import (
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

func TestLaunch(t *testing.T) {
	if got := launchCmd("com.android.settings"); !strings.Contains(got, "--pct-syskeys 0") || !strings.HasSuffix(got, "-p com.android.settings -c android.intent.category.LAUNCHER 1") {
		t.Fatalf("launchCmd = %q", got)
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
			err := launchResult("com.example.app", tt.res)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
