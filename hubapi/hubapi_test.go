package hubapi

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/holtdroid/molo/moloid"
)

const (
	phraseA = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
	phraseB = "legal winner thank year wave sausage worth useful legal winner thank yellow"
)

var now = time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)

func ident(t *testing.T, phrase string) *moloid.Identity {
	t.Helper()
	id, err := moloid.FromMnemonic(phrase)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStringToSign(t *testing.T) {
	tests := []struct {
		method, target, sentAt string
		body                   []byte
		want                   string
	}{
		{
			"post", "/v1/batches", "2026-12-03T10:15:00Z", []byte(`{"v":1}`),
			"molo-hub-v1\nPOST\n/v1/batches\n2026-12-03T10:15:00Z\nafbf9d0f3560b0fd7795e81c42a0a79ee6b6fc67e064f77826aee642cad28d91",
		},
		{
			"GET", "/v1/catalog?since=3", "2026-12-03T10:15:00Z", nil,
			"molo-hub-v1\nGET\n/v1/catalog?since=3\n2026-12-03T10:15:00Z\ne3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		},
	}
	for _, tt := range tests {
		if got := string(StringToSign(tt.method, tt.target, tt.sentAt, tt.body)); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

func TestSignVector(t *testing.T) {
	body := []byte(`{"v":1}`)
	r := httptest.NewRequest(http.MethodPost, "https://hub.example.dev/v1/batches", bytes.NewReader(body))
	Sign(r, ident(t, phraseA), body, now.Add(400*time.Millisecond))
	want := map[string]string{
		HeaderID:        "molo1d3hhc30g5xfqk2xfkj8ynjqzm4hynjqk7qs6lw7knd43mesf3e2qfhyrrp",
		HeaderSentAt:    "2026-12-03T10:15:00Z",
		HeaderSignature: "ed25519=2SWxuGuqx0mCo17Z013BnrsQcqUhb4rSOJGXfbCQKENSbK4t7E5JpPv1IYnhjJf58XmMmLNUecnxHMBJx_QJCw",
	}
	for k, v := range want {
		if got := r.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestVerify(t *testing.T) {
	a, b := ident(t, phraseA), ident(t, phraseB)
	body := []byte(`{"v":1,"seq":1}`)
	signed := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/v1/batches?x=1", nil)
		Sign(r, a, body, now)
		return r
	}
	tests := []struct {
		name   string
		mutate func(*http.Request) []byte
		at     time.Time
		err    error
	}{
		{"valid", func(*http.Request) []byte { return body }, now, nil},
		{"valid within window", func(*http.Request) []byte { return body }, now.Add(9 * time.Minute), nil},
		{"clock ahead", func(*http.Request) []byte { return body }, now.Add(-11 * time.Minute), ErrClock},
		{"clock behind", func(*http.Request) []byte { return body }, now.Add(11 * time.Minute), ErrClock},
		{"other body", func(*http.Request) []byte { return []byte(`{"v":1,"seq":2}`) }, now, ErrSignature},
		{"other method", func(r *http.Request) []byte { r.Method = http.MethodPut; return body }, now, ErrSignature},
		{"other path", func(r *http.Request) []byte { r.URL.Path = "/v1/merges"; return body }, now, ErrSignature},
		{"other query", func(r *http.Request) []byte { r.URL.RawQuery = "x=2"; return body }, now, ErrSignature},
		{"other id", func(r *http.Request) []byte { r.Header.Set(HeaderID, b.ID()); return body }, now, ErrSignature},
		{"bad id", func(r *http.Request) []byte { r.Header.Set(HeaderID, "molo1nope"); return body }, now, ErrSignature},
		{"no id", func(r *http.Request) []byte { r.Header.Del(HeaderID); return body }, now, ErrUnsigned},
		{"no signature", func(r *http.Request) []byte { r.Header.Del(HeaderSignature); return body }, now, ErrUnsigned},
		{"no time", func(r *http.Request) []byte { r.Header.Del(HeaderSentAt); return body }, now, ErrUnsigned},
		{"bad time", func(r *http.Request) []byte { r.Header.Set(HeaderSentAt, "yesterday"); return body }, now, ErrClock},
		{"other scheme", func(r *http.Request) []byte {
			r.Header.Set(HeaderSignature, "rsa="+r.Header.Get(HeaderSignature)[len(SignatureScheme):])
			return body
		}, now, ErrSignature},
		{"bad base64", func(r *http.Request) []byte { r.Header.Set(HeaderSignature, "ed25519=***"); return body }, now, ErrSignature},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := signed()
			got, err := Verify(r, tt.mutate(r), tt.at)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if err == nil && got != a.ID() {
				t.Fatalf("id = %s", got)
			}
		})
	}
}

func TestVerifyMerge(t *testing.T) {
	a, b := ident(t, phraseA), ident(t, phraseB)
	m := Merge{V: Version, From: a.ID(), Into: b.ID(), At: now, Nonce: "n1"}
	body := []byte(`{"merge":1}`)
	signed := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, PathMerges, nil)
		SignMerge(r, a, b, body, now)
		return r
	}
	tests := []struct {
		name   string
		doc    Merge
		mutate func(*http.Request)
		ok     bool
	}{
		{"valid", m, func(*http.Request) {}, true},
		{"swapped document", Merge{V: Version, From: b.ID(), Into: a.ID(), Nonce: "n1"}, func(*http.Request) {}, false},
		{"same id", Merge{V: Version, From: a.ID(), Into: a.ID(), Nonce: "n1"}, func(*http.Request) {}, false},
		{"no nonce", Merge{V: Version, From: a.ID(), Into: b.ID()}, func(*http.Request) {}, false},
		{"into signature missing", m, func(r *http.Request) { r.Header.Del(HeaderSignatureInto) }, false},
		{"from signature reused as into", m, func(r *http.Request) { r.Header.Set(HeaderSignatureInto, r.Header.Get(HeaderSignatureFrom)) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := signed()
			tt.mutate(r)
			if err := VerifyMerge(r, body, tt.doc, now); (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestBatchValidate(t *testing.T) {
	ok := Batch{V: 1, Instance: "in_1", Seq: 1, Days: []Day{{
		Date: "2026-12-02", Online: true,
		Counters: map[string]int64{"devices.created": 1}, Gauges: map[string]int64{"devices.count": 0},
	}}}
	with := func(f func(*Batch)) Batch {
		b := ok
		b.Days = append([]Day{}, ok.Days...)
		f(&b)
		return b
	}
	tests := []struct {
		name  string
		batch Batch
		ok    bool
	}{
		{"valid", ok, true},
		{"version", with(func(b *Batch) { b.V = 2 }), false},
		{"no instance", with(func(b *Batch) { b.Instance = "" }), false},
		{"zero seq", with(func(b *Batch) { b.Seq = 0 }), false},
		{"no days", with(func(b *Batch) { b.Days = nil }), false},
		{"too many days", with(func(b *Batch) { b.Days = make([]Day, MaxDays+1) }), false},
		{"bad date", with(func(b *Batch) { b.Days[0] = Day{Date: "02.12.2026"} }), false},
		{"duplicate date", with(func(b *Batch) { b.Days = append(b.Days, Day{Date: "2026-12-02"}) }), false},
		{"unknown counter", with(func(b *Batch) { b.Days[0] = Day{Date: "2026-12-02", Counters: map[string]int64{"apps.names": 1}} }), false},
		{"zero counter", with(func(b *Batch) { b.Days[0] = Day{Date: "2026-12-02", Counters: map[string]int64{"devices.created": 0}} }), false},
		{"unknown gauge", with(func(b *Batch) { b.Days[0] = Day{Date: "2026-12-02", Gauges: map[string]int64{"users.count": 1}} }), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.batch.Validate(); (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
