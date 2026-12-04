package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/push"
)

type pushBrowser struct {
	key  *ecdh.PrivateKey
	auth []byte
	mu   sync.Mutex
	got  []push.Message
}

func newPushBrowser() *pushBrowser {
	k, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return &pushBrowser{key: k, auth: a}
}

func (p *pushBrowser) handle(t *testing.T, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		salt, idlen := body[:16], int(body[20])
		asPub, err := ecdh.P256().NewPublicKey(body[21 : 21+idlen])
		if err != nil {
			t.Error(err)
			return
		}
		shared, _ := p.key.ECDH(asPub)
		prkKey, _ := hkdf.Extract(sha256.New, shared, p.auth)
		ikm, _ := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(p.key.PublicKey().Bytes())+string(asPub.Bytes()), 32)
		prk, _ := hkdf.Extract(sha256.New, ikm, salt)
		cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
		nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
		block, _ := aes.NewCipher(cek)
		gcm, _ := cipher.NewGCM(block)
		plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
		if err != nil {
			t.Error(err)
			return
		}
		var m push.Message
		_ = json.Unmarshal(plain[:len(plain)-1], &m)
		p.mu.Lock()
		p.got = append(p.got, m)
		p.mu.Unlock()
		w.WriteHeader(status)
	}
}

func (p *pushBrowser) take() []push.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.got
	p.got = nil
	return out
}

func TestWebPush(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/push", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)
	pb := newPushBrowser()
	h.mu.Lock()
	h.pushed = pb.handle(t, http.StatusCreated)
	h.mu.Unlock()

	state := decode[PushState](t, b.do(http.MethodGet, "/api/v1/push", nil))
	if raw, err := base64.RawURLEncoding.DecodeString(state.PublicKey); err != nil || len(raw) != 65 || state.Persistent || len(state.Subscriptions) != 0 {
		t.Fatalf("state = %+v", state)
	}
	in := map[string]any{
		"endpoint": h.push.URL + "/wpush/v2/abc", "label": "Firefox on Linux",
		"keys": map[string]any{"p256dh": base64.RawURLEncoding.EncodeToString(pb.key.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(pb.auth)},
	}
	rec := b.do(http.MethodPost, "/api/v1/push/subscriptions", in)
	b.expect(rec, http.StatusOK)
	sub := decode[push.Browser](t, rec)
	bad := map[string]any{"endpoint": "http://push.example.dev/x", "keys": in["keys"]}
	b.expect(b.do(http.MethodPost, "/api/v1/push/subscriptions", bad), http.StatusUnprocessableEntity)

	rec = b.do(http.MethodPost, "/api/v1/push/test", nil)
	b.expect(rec, http.StatusOK)
	if res := decode[push.Delivery](t, rec); res.Sent != 1 {
		t.Fatalf("test = %+v", res)
	}
	if got := pb.take(); len(got) != 1 || got[0].Kind != push.KindTest || got[0].URL != "/settings" {
		t.Fatalf("pushed %+v", got)
	}

	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))
	a := h.app.opts.Approvals.Ask(approvals.Ask{Device: d.ID, Agent: "Claude", AgentKind: "agent", Text: "Pay 4.99 €"})
	b.expect(b.do(http.MethodPost, "/api/v1/approvals/"+a.ID, map[string]any{"approve": true}), http.StatusOK)
	b.expect(b.do(http.MethodPut, "/api/v1/variables/PROMO", map[string]any{"kind": "secret", "value": secretValue}), http.StatusOK)
	if _, err := h.app.opts.Notifications.Send(ctx, notify.Input{Sender: "promo", SenderKind: notify.SenderScript, Title: "Needs a code", Body: "code " + secretValue}); err != nil {
		t.Fatal(err)
	}
	h.app.Push.Wait()
	got := pb.take()
	want := map[string]push.Message{
		push.KindApproval:     {Kind: push.KindApproval, Title: "Claude needs your OK", Body: "Pay 4.99 €", URL: "/devices/" + d.ID, Tag: a.ID},
		push.KindNotification: {Kind: push.KindNotification, Title: "Needs a code", URL: "/inbox"},
	}
	if len(got) != 2 {
		t.Fatalf("pushed %+v", got)
	}
	for _, m := range got {
		w := want[m.Kind]
		if m.Title != w.Title || m.URL != w.URL || w.Tag != "" && m.Tag != w.Tag || w.Body != "" && m.Body != w.Body {
			t.Fatalf("pushed %+v, want %+v", m, w)
		}
		if strings.Contains(m.Body, secretValue) {
			t.Fatalf("a secret reached push: %+v", m)
		}
	}

	h.mu.Lock()
	h.pushed = pb.handle(t, http.StatusGone)
	h.mu.Unlock()
	if res := decode[push.Delivery](t, b.do(http.MethodPost, "/api/v1/push/test", nil)); res.Dropped != 1 {
		t.Fatalf("gone = %+v", res)
	}
	if state := decode[PushState](t, b.do(http.MethodGet, "/api/v1/push", nil)); len(state.Subscriptions) != 0 {
		t.Fatalf("a gone subscription stayed: %+v", state)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/push/subscriptions/"+sub.ID, nil), http.StatusNotFound)
}
