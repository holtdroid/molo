package owner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"

	"github.com/holtdroid/molo/internal/db"
)

const origin = "https://molo.example.dev"

var rp = virtualwebauthn.RelyingParty{ID: "molo.example.dev", Name: "Molo", Origin: origin}

func TestMain(m *testing.M) {
	params = argonParams{memory: 64, time: 1, threads: 1}
	os.Exit(m.Run())
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func token(link string) string           { return link[strings.Index(link, "#token=")+len("#token="):] }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newService(t *testing.T) (*Service, *clock) {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c := &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	s, err := New(d, Options{PublicURL: origin, SessionKey: []byte(strings.Repeat("k", 32)), SessionTTL: 24 * time.Hour, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}

func TestPassword(t *testing.T) {
	hash, err := hashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, hash, password string
		ok                   bool
		err                  bool
	}{
		{"right", hash, "correct horse battery", true, false},
		{"wrong", hash, "correct horse battery!", false, false},
		{"other algorithm", strings.Replace(hash, "argon2id", "argon2i", 1), "correct horse battery", false, true},
		{"garbage", "$argon2id$x", "x", false, true},
		{"bad salt", strings.Join(append(strings.Split(hash, "$")[:4], "!!", "AAAA"), "$"), "x", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := verifyPassword(tt.hash, tt.password)
			if ok != tt.ok || (err != nil) != tt.err {
				t.Fatalf("verify = %v, %v", ok, err)
			}
		})
	}
	for _, p := range []string{"short", strings.Repeat("x", MaxPasswordLen+1)} {
		if checkPassword(p) == nil {
			t.Errorf("checkPassword(%d chars) passed", len(p))
		}
	}
}

func TestLimiter(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	l := NewLimiter(time.Minute, 2, c.now)
	steps := []struct {
		key     string
		advance time.Duration
		want    bool
	}{
		{"a", 0, true},
		{"a", 0, true},
		{"a", 0, false},
		{"b", 0, true},
		{"a", time.Minute, true},
		{"a", 0, false},
		{"a", time.Hour, true},
	}
	for i, s := range steps {
		c.advance(s.advance)
		if got := l.Allow(s.key); got != s.want {
			t.Fatalf("step %d: Allow(%s) = %v", i, s.key, got)
		}
	}
}

func TestSetupAndLogin(t *testing.T) {
	ctx := context.Background()
	s, c := newService(t)

	old, ok, err := s.SetupLink(ctx)
	if err != nil || !ok || !strings.HasPrefix(old, origin+"/setup#token=") {
		t.Fatalf("SetupLink = %q %v %v", old, ok, err)
	}
	link, _, _ := s.SetupLink(ctx)
	if _, err := s.Setup(ctx, token(old), "long enough password"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("an older setup link worked: %v", err)
	}
	if _, err := s.Setup(ctx, token(link), "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak password: %v", err)
	}
	sess, err := s.Setup(ctx, token(link), "long enough password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, token(link), "long enough password"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("setup link reused: %v", err)
	}
	if _, ok, _ := s.SetupLink(ctx); ok {
		t.Fatal("setup link issued with an owner")
	}
	st, _ := s.Status(ctx)
	if !st.Exists || !st.PasswordSet || st.Passkeys != 0 {
		t.Fatalf("status = %+v", st)
	}
	cookie := s.Cookie(sess)
	if !cookie.Secure || !cookie.HttpOnly || cookie.Name != CookieName {
		t.Fatalf("cookie = %+v", cookie)
	}
	if _, err := s.Authenticate(ctx, cookie.Value); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		password string
		err      error
	}{
		{"long enough password", nil},
		{"wrong password!!", ErrBadCredentials},
		{"", ErrBadCredentials},
	}
	for _, tt := range tests {
		if _, err := s.Login(ctx, tt.password); !errors.Is(err, tt.err) {
			t.Errorf("Login(%q) = %v", tt.password, err)
		}
	}

	if !sess.Recent(c.now()) {
		t.Fatal("fresh session isn't recent")
	}
	c.advance(RecentAuth + time.Second)
	again, _ := s.Authenticate(ctx, cookie.Value)
	if again.Recent(c.now()) {
		t.Fatal("old sign-in counts as recent")
	}
	if _, err := s.ChangePassword(ctx, again, "another long password"); !errors.Is(err, ErrReauth) {
		t.Fatalf("ChangePassword without re-auth: %v", err)
	}

	rec, err := s.RecoveryLink(ctx)
	if err != nil || !strings.HasPrefix(rec, origin+"/recover#token=") {
		t.Fatalf("RecoveryLink = %q %v", rec, err)
	}
	if _, err := s.Authenticate(ctx, cookie.Value); err != nil {
		t.Fatal("issuing a recovery link must not sign out yet")
	}
	recovered, err := s.Setup(ctx, token(rec), "brand new password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, cookie.Value); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old session survived recovery: %v", err)
	}
	if _, err := s.Authenticate(ctx, s.Cookie(recovered).Value); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "long enough password"); !errors.Is(err, ErrBadCredentials) {
		t.Fatal("old password still works")
	}

	c.advance(25 * time.Hour)
	if _, err := s.Authenticate(ctx, s.Cookie(recovered).Value); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired session accepted: %v", err)
	}
	for _, v := range []string{"", "garbage", strings.Repeat("a.", 3)} {
		if _, err := s.Authenticate(ctx, v); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authenticate(%q) = %v", v, err)
		}
	}
}

func TestRecoveryNeedsOwner(t *testing.T) {
	s, _ := newService(t)
	if _, err := s.RecoveryLink(context.Background()); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("err = %v", err)
	}
}

type authenticator struct {
	auth  virtualwebauthn.Authenticator
	creds []virtualwebauthn.Credential
}

func (a *authenticator) register(t *testing.T, s *Service, tok string, sess *Session) (Session, error) {
	t.Helper()
	ctx := context.Background()
	creation, cookie, err := s.BeginRegister(ctx, tok, sess)
	if err != nil {
		return Session{}, err
	}
	opts, err := virtualwebauthn.ParseAttestationOptions(mustJSON(t, creation))
	if err != nil {
		t.Fatal(err)
	}
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	a.auth.Options.UserHandle = []byte(opts.UserID)
	a.auth.AddCredential(cred)
	a.creds = append(a.creds, cred)
	resp := virtualwebauthn.CreateAttestationResponse(rp, a.auth, cred, *opts)
	return s.FinishRegister(ctx, cookie.Value, tok, " Laptop ", sess, []byte(resp))
}

func (a *authenticator) login(t *testing.T, s *Service) (Session, error) {
	t.Helper()
	ctx := context.Background()
	assertion, cookie, err := s.BeginLogin(ctx)
	if err != nil {
		return Session{}, err
	}
	opts, err := virtualwebauthn.ParseAssertionOptions(mustJSON(t, assertion))
	if err != nil {
		t.Fatal(err)
	}
	resp := virtualwebauthn.CreateAssertionResponse(rp, a.auth, a.creds[0], *opts)
	return s.FinishLogin(ctx, cookie.Value, []byte(resp))
}

func TestPasskeys(t *testing.T) {
	ctx := context.Background()
	s, c := newService(t)
	a := &authenticator{auth: virtualwebauthn.NewAuthenticator()}

	if _, _, err := s.BeginLogin(ctx); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("BeginLogin without owner: %v", err)
	}
	if _, err := a.register(t, s, "", nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("register without link or session: %v", err)
	}
	link, _, _ := s.SetupLink(ctx)
	sess, err := a.register(t, s, token(link), nil)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := s.Passkeys(ctx)
	if len(keys) != 1 || keys[0].Name != "Laptop" {
		t.Fatalf("passkeys = %+v", keys)
	}
	st, _ := s.Status(ctx)
	if !st.Exists || st.PasswordSet {
		t.Fatalf("status = %+v", st)
	}

	c.advance(time.Hour)
	if _, err := s.Login(ctx, "anything at all"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("password login without a password: %v", err)
	}
	signed, err := a.login(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if !signed.Recent(c.now()) {
		t.Fatal("passkey sign-in isn't recent")
	}
	if _, err := s.DeletePasskey(ctx, signed, keys[0].ID); !errors.Is(err, ErrLastCredential) {
		t.Fatalf("deleted the last credential: %v", err)
	}

	stale := sess
	if _, err := a.register(t, s, "", &stale); !errors.Is(err, ErrReauth) {
		t.Fatalf("second passkey from a stale session: %v", err)
	}
	if _, err := a.register(t, s, "", &signed); err != nil {
		t.Fatal(err)
	}
	keys, _ = s.Passkeys(ctx)
	if len(keys) != 2 {
		t.Fatalf("passkeys = %d", len(keys))
	}
	tests := []struct {
		name string
		sess Session
		id   string
		err  error
	}{
		{"stale session", sess, keys[0].ID, ErrReauth},
		{"unknown id", signed, "AAAA", ErrNotFound},
		{"bad id", signed, "!", ErrNotFound},
		{"deleted", signed, keys[1].ID, nil},
		{"now the last one", signed, keys[0].ID, ErrLastCredential},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.DeletePasskey(ctx, tt.sess, tt.id); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
		})
	}

	_, cookie, _ := s.BeginLogin(ctx)
	if _, err := s.FinishRegister(ctx, cookie.Value, "", "x", &signed, nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("login challenge used for registration: %v", err)
	}
	c.advance(10 * time.Minute)
	if _, err := s.FinishLogin(ctx, cookie.Value, nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired challenge: %v", err)
	}
}
