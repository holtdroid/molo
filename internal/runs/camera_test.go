package runs_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/runs"
)

const scanCoupon = `export const meta = { name: "Scan coupon", needs: ["screen", "input"] } satisfies Meta

// Shows the coupon's QR to the app's scanner and puts the camera back
export async function run() {
  try {
    await step({
      why: "Show the coupon QR to the scanner in the app",
      done: () => false,
      act: () => camera.feed({ code: { format: "qr", text: "COUPON-42" } }),
      verify: () => true,
    })
  } finally {
    await camera.off()
  }
}
`

func TestCameraFeed(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		caps   []string
		status string
		does   []string
	}{
		{"feeds and turns off", []string{"screen", "input"}, runs.StatusOK, []string{`"camera":{"code":{"format":"qr","text":"COUPON-42"}}`, `"camera":"off"`}},
		{"needs input", []string{"screen"}, runs.StatusError, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := setup(t, map[string]string{"scan-coupon": scanCoupon})
			run, err := e.runner.Start(ctx, runs.StartInput{Slug: "scan-coupon", Device: "d1", Caps: tt.caps})
			if err != nil {
				if tt.status == runs.StatusError {
					return
				}
				t.Fatal(err)
			}
			run, err = e.runner.Wait(ctx, run.ID, 30*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != tt.status {
				t.Fatalf("run %+v", run)
			}
			e.device.mu.Lock()
			defer e.device.mu.Unlock()
			if len(e.device.does) != len(tt.does) {
				t.Fatalf("device.do %v", e.device.does)
			}
			for i, want := range tt.does {
				if !strings.Contains(e.device.does[i], want) || !strings.Contains(e.device.does[i], `"observe":"none"`) {
					t.Fatalf("device.do %d = %s, want %s", i, e.device.does[i], want)
				}
			}
		})
	}
}

func TestOnPrompt(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var asked []runs.Prompt
	e := setupOpts(t, map[string]string{"greenleaf-sync": greenleaf}, nil, func(p runs.Prompt) {
		mu.Lock()
		asked = append(asked, p)
		mu.Unlock()
	})
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "greenleaf-sync", Device: "d1"})
	if err != nil {
		t.Fatal(err)
	}
	choice := 0
	answer(t, e.runner, runs.PromptChoose, runs.Answer{Choice: &choice}, nil)
	_ = e.runner.Answer(waitPrompt(t, e.runner), runs.Answer{Cancel: true})
	_, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 || asked[0].Kind != runs.PromptChoose || asked[0].Question != "Which store?" || asked[0].Name != "Greenleaf sync" || asked[1].Kind != runs.PromptConfirm {
		t.Fatalf("asked %+v", asked)
	}
}

func waitPrompt(t *testing.T, r *runs.Runner) string {
	t.Helper()
	for range 2000 {
		if p := r.Prompts(); len(p) > 0 {
			return p[0].ID
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no question")
	return ""
}
