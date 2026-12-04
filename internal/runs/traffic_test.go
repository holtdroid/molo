package runs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/traffic"
)

type fakeTraffic struct {
	mu     sync.Mutex
	mode   traffic.Mode
	flows  []contract.DevToolsRequest
	opened []string
	closed []string
}

func (f *fakeTraffic) Mode(string) traffic.Mode {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mode
}

func (f *fakeTraffic) AgentOpen(_ context.Context, _, by string, d time.Duration) (traffic.Window, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, fmt.Sprintf("%s %s", by[:strings.LastIndex(by, " · ")], d))
	return traffic.Window{ID: "w_1", By: by}, nil
}

func (f *fakeTraffic) Close(_ context.Context, _, window string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, window)
}

func (f *fakeTraffic) add(url, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seq := int64(len(f.flows) + 1)
	f.flows = append(f.flows, contract.DevToolsRequest{
		ID: fmt.Sprintf("mitm.%d", seq), Seq: seq, Method: "GET", URL: url, Status: 200, MimeType: "application/json", Body: body,
	})
}

func (f *fakeTraffic) AgentFlows(_ context.Context, _ string, q contract.MITMQuery) (contract.MITMFlows, error) {
	match, err := q.Matcher()
	if err != nil {
		return contract.MITMFlows{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := contract.MITMFlows{Flows: []contract.DevToolsRequest{}, Last: int64(len(f.flows))}
	for _, r := range f.flows {
		if match(r) && (q.Limit == 0 || len(out.Flows) < q.Limit || !q.Windowed()) {
			r.Body = ""
			out.Flows = append(out.Flows, r)
		}
	}
	if !q.Windowed() && q.Limit > 0 && len(out.Flows) > q.Limit {
		out.Flows = out.Flows[len(out.Flows)-q.Limit:]
	}
	return out, nil
}

func (f *fakeTraffic) AgentFlow(_ context.Context, _, id string) (contract.DevToolsRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.flows {
		if r.ID == id {
			return r, nil
		}
	}
	return contract.DevToolsRequest{}, contract.ErrNotFound
}

func (f *fakeTraffic) AgentLast(context.Context, string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return int64(len(f.flows)), nil
}

type trafficDevice struct {
	*fakeDevice
	tr *fakeTraffic
}

func (d trafficDevice) ScriptDo(ctx context.Context, a activity.Actor, dev string, params json.RawMessage) (any, error) {
	d.tr.add("https://api.example.com/v1/cart", `{"items":[{"sku":"A-100","qty":2}],"token":"s3cret-cart"}`)
	d.tr.add("https://cdn.example.com/logo.png", "")
	return d.fakeDevice.ScriptDo(ctx, a, dev, params)
}

const cartScript = `export const meta = { name: "Cart", needs: ["screen", "input", "traffic"] } as const satisfies Meta

// Opens the cart and reads the cart API's answer instead of the screen
export async function run() {
  let flows: Flow[] = []
  let cart: unknown = null
  await step({
    why: "Open the cart and read what the cart API answered",
    done: async () => false,
    act: async () => {
      flows = await traffic.capture(() => device.do([{ tap: "text~=Cart" }]), { host: "example.com" })
    },
    verify: async () => {
      const flow = await traffic.waitFor({ host: "api.example.com", path: "/v1/cart" }, { timeoutMs: 500 })
      cart = await traffic.json(flow)
      return true
    },
  })
  const none = await traffic.waitFor({ path: "/v2/" }, { timeoutMs: 100 }).then(() => "found", (e) => String(e))
  return { urls: flows.map((f) => f.url), cart, none }
}
`

func TestScriptTraffic(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"cart": cartScript})
	tr := &fakeTraffic{mode: traffic.ModeOnDemand}
	tr.add("https://api.example.com/v1/cart", `{"old":true}`)
	r, err := runs.New(ctx, runs.Options{
		DB: e.db, Studio: e.studio, Device: trafficDevice{e.device, tr}, Activity: e.act, Leases: e.leases, Traffic: tr,
		Vars: newFakeVars("s3cret-cart"), Command: self, Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)

	run, err := r.Start(ctx, runs.StartInput{Slug: "cart", Caps: []string{"screen", "input", "traffic"}})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = r.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK {
		t.Fatalf("run %+v", run)
	}
	var got struct {
		URLs []string       `json:"urls"`
		Cart map[string]any `json:"cart"`
		None string         `json:"none"`
	}
	if err := json.Unmarshal(run.Result, &got); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.URLs, " ") != "https://api.example.com/v1/cart https://cdn.example.com/logo.png" {
		t.Fatalf("captured %v", got.URLs)
	}
	if got.Cart["items"] == nil || got.Cart["token"] != "***" || got.Cart["old"] != nil {
		t.Fatalf("cart %v", got.Cart)
	}
	if !strings.Contains(got.None, "no matching flow") {
		t.Fatalf("waitFor without a match: %q", got.None)
	}
	if strings.Join(tr.opened, ",") != "script · cart 5m0s" || strings.Join(tr.closed, ",") != "w_1" {
		t.Fatalf("windows opened %v, closed %v", tr.opened, tr.closed)
	}
	if row, err := e.db.GetScriptRun(ctx, run.ID); err != nil || !run.Traffic || !row.Traffic {
		t.Fatalf("a run with traffic is not marked: %v, stored %v, %v", run.Traffic, row.Traffic, err)
	}
	if hidden := run.Redacted(); hidden.Result != nil || hidden.Log != nil {
		t.Fatalf("redacted run %+v", hidden)
	}

	denied, err := r.Start(ctx, runs.StartInput{Slug: "cart", Caps: []string{"screen", "input"}})
	if err != nil {
		t.Fatal(err)
	}
	denied, _ = r.Wait(ctx, denied.ID, 30*time.Second)
	if denied.Status != runs.StatusError || !strings.Contains(denied.Error, `needs "traffic" in meta.needs`) {
		t.Fatalf("run without traffic %+v", denied)
	}
	if denied.Traffic || denied.Redacted().Error != denied.Error {
		t.Fatalf("a run without traffic is marked: %+v", denied)
	}
}
