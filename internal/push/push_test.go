package push_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/push"
)

type browser struct {
	key    *ecdh.PrivateKey
	auth   []byte
	status int
	mu     sync.Mutex
	got    []push.Message
	auths  []string
}

func newBrowser(status int) *browser {
	k, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return &browser{key: k, auth: a, status: status}
}

func (b *browser) open(t *testing.T, body []byte) push.Message {
	t.Helper()
	salt, idlen := body[:16], int(body[20])
	asPub, err := ecdh.P256().NewPublicKey(body[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := b.key.ECDH(asPub)
	prkKey, _ := hkdf.Extract(sha256.New, shared, b.auth)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(asPub.Bytes()), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	var m push.Message
	if err := json.Unmarshal(plain[:len(plain)-1], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (b *browser) serve(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("headers: %v", r.Header)
		}
		m := b.open(t, body)
		b.mu.Lock()
		b.got = append(b.got, m)
		b.auths = append(b.auths, r.Header.Get("Authorization"))
		b.mu.Unlock()
		w.WriteHeader(b.status)
	}
}

func (b *browser) input(endpoint string) push.SubscribeInput {
	return push.SubscribeInput{
		Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(b.key.PublicKey().Bytes()),
		Auth: base64.RawURLEncoding.EncodeToString(b.auth), Label: "Firefox on Linux",
	}
}

func openDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func key(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func TestSend(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		status int
		want   push.Delivery
		left   int
	}{
		{"created", http.StatusCreated, push.Delivery{Sent: 1}, 1},
		{"gone", http.StatusGone, push.Delivery{Dropped: 1}, 0},
		{"not found", http.StatusNotFound, push.Delivery{Dropped: 1}, 0},
		{"server error", http.StatusInternalServerError, push.Delivery{Failed: 1}, 1},
		{"too large", http.StatusRequestEntityTooLarge, push.Delivery{Failed: 1}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBrowser(tt.status)
			ts := httptest.NewTLSServer(b.serve(t))
			defer ts.Close()
			s, err := push.New(ctx, push.Options{DB: openDB(t), AtRestKey: key(1), Subject: "https://molo.example.dev", HTTP: ts.Client()})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Subscribe(ctx, b.input(ts.URL+"/push/abc")); err != nil {
				t.Fatal(err)
			}
			msg := push.Message{Kind: push.KindApproval, Title: "Approve: Pay 4.99 €", Body: strings.Repeat("x", 400), URL: "/devices/d1", Tag: "ap_1"}
			res, err := s.Send(ctx, msg)
			if err != nil {
				t.Fatal(err)
			}
			if res != tt.want {
				t.Fatalf("result = %+v, want %+v", res, tt.want)
			}
			list, _ := s.List(ctx)
			if len(list) != tt.left {
				t.Fatalf("%d subscriptions left, want %d", len(list), tt.left)
			}
			if len(b.got) != 1 || b.got[0].Title != msg.Title || b.got[0].URL != "/devices/d1" || len([]rune(b.got[0].Body)) != push.MaxBody {
				t.Fatalf("delivered %+v", b.got)
			}
			checkVAPID(t, b.auths[0], s.PublicKey(), ts.URL)
		})
	}
}

func checkVAPID(t *testing.T, header, public, audience string) {
	t.Helper()
	tok, k, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok || k != public {
		t.Fatalf("authorization %q", header)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(public)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) { return pub, nil }, jwt.WithValidMethods([]string{"ES256"})); err != nil {
		t.Fatal(err)
	}
	if claims["aud"] != audience || claims["sub"] != "https://molo.example.dev" {
		t.Fatalf("claims %v", claims)
	}
}

func TestSubscribe(t *testing.T) {
	ctx := context.Background()
	s, err := push.New(ctx, push.Options{DB: openDB(t), AtRestKey: key(1)})
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(201)
	good := b.input("https://push.example.dev/x")
	tests := []struct {
		name string
		edit func(*push.SubscribeInput)
		err  string
	}{
		{"ok", func(*push.SubscribeInput) {}, ""},
		{"http", func(in *push.SubscribeInput) { in.Endpoint = "http://push.example.dev/x" }, "https"},
		{"no host", func(in *push.SubscribeInput) { in.Endpoint = "https:///x" }, "endpoint"},
		{"bad key", func(in *push.SubscribeInput) { in.P256dh = "AAAA" }, "P-256"},
		{"short auth", func(in *push.SubscribeInput) { in.Auth = "AAAA" }, "16 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := good
			tt.edit(&in)
			_, err := s.Subscribe(ctx, in)
			if tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
				t.Fatalf("err = %v, want %q", err, tt.err)
			}
		})
	}
	again, err := s.Subscribe(ctx, good)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(ctx)
	if len(list) != 1 || list[0].ID != again.ID && list[0].Endpoint != good.Endpoint {
		t.Fatalf("resubscribing made %+v", list)
	}
	for i := range push.MaxSubscriptions - 1 {
		in := good
		in.Endpoint += string(rune('a' + i))
		if _, err := s.Subscribe(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	extra := good
	extra.Endpoint += "-full"
	if _, err := s.Subscribe(ctx, extra); !errors.Is(err, push.ErrFull) {
		t.Fatalf("err = %v, want full", err)
	}
	if _, err := s.Subscribe(ctx, good); err != nil {
		t.Fatalf("a known browser renews at the limit: %v", err)
	}
	if err := s.Unsubscribe(ctx, "", good.Endpoint); err != nil {
		t.Fatal(err)
	}
	if err := s.Unsubscribe(ctx, "ps_nope", ""); !errors.Is(err, push.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestKeyPersists(t *testing.T) {
	ctx := context.Background()
	d := openDB(t)
	first, err := push.New(ctx, push.Options{DB: d, AtRestKey: key(1), Now: func() time.Time { return time.Unix(1e9, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Subscribe(ctx, newBrowser(201).input("https://push.example.dev/1")); err != nil {
		t.Fatal(err)
	}
	same, _ := push.New(ctx, push.Options{DB: d, AtRestKey: key(1)})
	if same.PublicKey() != first.PublicKey() {
		t.Fatal("the key changed across restarts")
	}
	if list, _ := same.List(ctx); len(list) != 1 {
		t.Fatalf("subscriptions %v", list)
	}
	other, _ := push.New(ctx, push.Options{DB: d, AtRestKey: key(2)})
	if other.PublicKey() == first.PublicKey() {
		t.Fatal("a new sessionKey kept the key")
	}
	if list, _ := other.List(ctx); len(list) != 0 {
		t.Fatalf("subscriptions under the old key survived: %v", list)
	}
}

func TestSendSlowServiceDoesNotDelayOthers(t *testing.T) {
	stop := make(chan struct{})
	hang := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer hang.Close()
	defer close(stop)
	b := newBrowser(http.StatusCreated)
	good := httptest.NewTLSServer(b.serve(t))
	defer good.Close()
	var mu sync.Mutex
	now := time.Unix(1e9, 0)
	tick := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	s, err := push.New(context.Background(), push.Options{DB: openDB(t), AtRestKey: key(1), HTTP: good.Client(), Now: tick})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Subscribe(context.Background(), newBrowser(201).input(hang.URL+"/slow")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Subscribe(context.Background(), b.input(good.URL+"/fast")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	res, err := s.Send(ctx, push.Message{Kind: push.KindTest, Title: "hi", URL: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if res != (push.Delivery{Sent: 1, Failed: 1}) {
		t.Fatalf("result = %+v", res)
	}
}

func TestSendDropsAfterFailures(t *testing.T) {
	ctx := context.Background()
	b := newBrowser(http.StatusBadRequest)
	ts := httptest.NewTLSServer(b.serve(t))
	defer ts.Close()
	s, err := push.New(ctx, push.Options{DB: openDB(t), AtRestKey: key(1), HTTP: ts.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Subscribe(ctx, b.input(ts.URL+"/x")); err != nil {
		t.Fatal(err)
	}
	var last push.Delivery
	for range 5 {
		if last, err = s.Send(ctx, push.Message{Kind: push.KindTest, Title: "hi", URL: "/"}); err != nil {
			t.Fatal(err)
		}
	}
	if last != (push.Delivery{Dropped: 1}) {
		t.Fatalf("fifth send = %+v", last)
	}
	if list, _ := s.List(ctx); len(list) != 0 {
		t.Fatalf("left %+v", list)
	}
}

func TestSubscribeLimitUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	s, err := push.New(ctx, push.Options{DB: openDB(t), AtRestKey: key(1), AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(201)
	var wg sync.WaitGroup
	for i := range push.MaxSubscriptions + 10 {
		wg.Go(func() { _, _ = s.Subscribe(ctx, b.input(fmt.Sprintf("https://push.example/%d", i))) })
	}
	wg.Wait()
	if list, _ := s.List(ctx); len(list) != push.MaxSubscriptions {
		t.Fatalf("%d subscriptions", len(list))
	}
}
