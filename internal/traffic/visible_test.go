package traffic

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

type ring struct {
	flows  []contract.DevToolsRequest
	arrive [][]contract.DevToolsRequest
	reads  int
	waited []int
}

func (r *ring) read(_ context.Context, q contract.MITMQuery) (contract.MITMFlows, error) {
	r.reads++
	r.waited = append(r.waited, q.Wait)
	match, err := q.Matcher()
	if err != nil {
		return contract.MITMFlows{}, err
	}
	answer := func() contract.MITMFlows {
		last := int64(0)
		if len(r.flows) > 0 {
			last = r.flows[len(r.flows)-1].Seq
		}
		out := contract.MITMFlows{Flows: []contract.DevToolsRequest{}, Last: last}
		if q.Windowed() {
			for _, f := range r.flows {
				if !match(f) {
					continue
				}
				if q.Limit > 0 && len(out.Flows) == q.Limit {
					out.More, out.Last = true, out.Flows[len(out.Flows)-1].Seq
					break
				}
				out.Flows = append(out.Flows, f)
			}
			return out
		}
		for _, f := range slices.Backward(r.flows) {
			if q.Limit > 0 && len(out.Flows) == q.Limit {
				break
			}
			if match(f) {
				out.Flows = append(out.Flows, f)
			}
		}
		slices.Reverse(out.Flows)
		return out
	}
	out := answer()
	if len(out.Flows) == 0 && q.Wait > 0 && len(r.arrive) > 0 {
		r.flows = append(r.flows, r.arrive[0]...)
		r.arrive = r.arrive[1:]
		out = answer()
	}
	return out, nil
}

func flow(seq int64, host string) contract.DevToolsRequest {
	return contract.DevToolsRequest{ID: host + "-" + string(rune('a'+seq)), Seq: seq, WallEnd: seq * 1000, URL: "https://" + host + "/x"}
}

func ids(list []contract.DevToolsRequest) []int64 {
	out := []int64{}
	for _, f := range list {
		out = append(out, f.Seq)
	}
	return out
}

func TestVisible(t *testing.T) {
	hide := func(f contract.DevToolsRequest) bool { return strings.HasPrefix(f.URL, "https://bank.example") }
	now := func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }
	mixed := []contract.DevToolsRequest{flow(1, "shop.example"), flow(2, "bank.example"), flow(3, "bank.example"), flow(4, "shop.example"), flow(5, "bank.example")}
	tests := []struct {
		name   string
		flows  []contract.DevToolsRequest
		arrive [][]contract.DevToolsRequest
		q      contract.MITMQuery
		want   []int64
		more   bool
		last   int64
	}{
		{"newest without since skips hidden", mixed, nil, contract.MITMQuery{Limit: 1}, []int64{4}, false, 5},
		{"newest two", mixed, nil, contract.MITMQuery{Limit: 2}, []int64{1, 4}, false, 5},
		{"windowed limit 1 past hidden", mixed, nil, contract.MITMQuery{Since: 1, Limit: 1}, []int64{4}, true, 4},
		{"windowed pages to the limit", mixed, nil, contract.MITMQuery{SinceTime: 1, Limit: 2}, []int64{1, 4}, true, 4},
		{"windowed all", mixed, nil, contract.MITMQuery{Since: 1}, []int64{4}, false, 5},
		{"windowed only hidden left", mixed, nil, contract.MITMQuery{Since: 4, Limit: 1}, []int64{}, false, 5},
		{
			"wait past a hidden flow", mixed[:1],
			[][]contract.DevToolsRequest{{flow(2, "bank.example")}, {flow(3, "shop.example")}},
			contract.MITMQuery{Since: 1, Limit: 1, Wait: 5000},
			[]int64{3},
			false, 3,
		},
		{
			"wait without since past a hidden flow", nil,
			[][]contract.DevToolsRequest{{flow(1, "bank.example")}, {flow(2, "bank.example"), flow(3, "shop.example")}},
			contract.MITMQuery{Limit: 1, Wait: 5000},
			[]int64{3},
			false, 3,
		},
		{
			"wait ends with only hidden flows", mixed[:1],
			[][]contract.DevToolsRequest{{flow(2, "bank.example")}},
			contract.MITMQuery{Since: 1, Limit: 1, Wait: 5000},
			[]int64{},
			false, 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &ring{flows: slices.Clone(tt.flows), arrive: tt.arrive}
			got, err := visible(context.Background(), r.read, tt.q, hide, now)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ids(got.Flows), tt.want) || got.More != tt.more || got.Last != tt.last {
				t.Fatalf("got %v more=%v last=%d, want %v more=%v last=%d", ids(got.Flows), got.More, got.Last, tt.want, tt.more, tt.last)
			}
		})
	}
}

func TestVisibleBounded(t *testing.T) {
	var flows []contract.DevToolsRequest
	for i := range int64(200) {
		flows = append(flows, flow(i+1, "bank.example"))
	}
	r := &ring{flows: flows}
	got, err := visible(context.Background(), r.read, contract.MITMQuery{Since: 0, SinceTime: 1, Limit: 1}, func(contract.DevToolsRequest) bool { return true }, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Flows) != 0 || !got.More || got.Last != maxPages || r.reads != maxPages {
		t.Fatalf("got %v more=%v last=%d after %d reads", ids(got.Flows), got.More, got.Last, r.reads)
	}
}
