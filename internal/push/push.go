// Package push sends Web Push to the owner's browsers: VAPID keys kept in
// the database, one subscription per browser, RFC 8291 payloads, and
// subscriptions the push service no longer knows (404, 410) dropped.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"

	"github.com/holtdroid/molo/internal/db"
)

const (
	MaxSubscriptions = 20
	MaxTitle         = 80
	MaxBody          = 300
	maxLabel         = 60
	ttl              = 12 * time.Hour
	sendTimeout      = 15 * time.Second
	maxFailures      = 5
	KindApproval     = "approval"
	KindNotification = "notification"
	KindPrompt       = "prompt"
	KindTest         = "test"
)

var (
	ErrInvalid  = errors.New("push: invalid subscription")
	ErrNotFound = errors.New("push: no such subscription")
	ErrFull     = fmt.Errorf("push: at most %d browsers", MaxSubscriptions)
)

// Message is what the service worker shows; URL is a path of the panel.
type Message struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
}

type Browser struct {
	ID        string     `json:"id"`
	Endpoint  string     `json:"endpoint" doc:"the push service URL, which tells the panel which browser is this one"`
	Label     string     `json:"label" doc:"browser and system, from the panel"`
	CreatedAt time.Time  `json:"createdAt"`
	SentAt    *time.Time `json:"sentAt,omitempty"`
	Failures  int64      `json:"failures" doc:"failed sends in a row"`
}

type SubscribeInput struct {
	Endpoint string
	P256dh   string
	Auth     string
	Label    string
}

type Options struct {
	DB        *db.DB
	AtRestKey []byte
	// Subject is the VAPID contact: the panel's https origin or a mailto:.
	Subject string
	HTTP    *http.Client
	Now     func() time.Time
	Logger  *slog.Logger
	// AllowHTTP accepts http:// endpoints; only tests set it.
	AllowHTTP bool
}

type Service struct {
	opts   Options
	key    *ecdsa.PrivateKey
	public string
	wg     sync.WaitGroup
	subMu  sync.Mutex
}

func New(ctx context.Context, opts Options) (*Service, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.HTTP == nil {
		opts.HTTP = &http.Client{Timeout: sendTimeout}
	}
	if opts.Subject == "" {
		opts.Subject = "mailto:owner@molo.invalid"
	}
	s := &Service{opts: opts}
	if err := s.loadKey(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) loadKey(ctx context.Context) error {
	row, err := s.opts.DB.GetPushKey(ctx)
	switch {
	case err == nil:
		raw, oerr := s.open(row.PrivateKeyEnc)
		if oerr == nil {
			if k, perr := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw); perr == nil {
				return s.use(k)
			}
		}
		s.opts.Logger.Warn("web push: the stored VAPID key doesn't open with this sessionKey; making a new one, browsers subscribe again")
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	raw, err := k.Bytes()
	if err != nil {
		return err
	}
	enc, err := s.seal(raw)
	if err != nil {
		return err
	}
	if err := s.opts.DB.DeleteAllPushSubscriptions(ctx); err != nil {
		return err
	}
	if err := s.opts.DB.PutPushKey(ctx, db.PutPushKeyParams{PrivateKeyEnc: enc, CreatedAt: s.opts.Now().UTC()}); err != nil {
		return err
	}
	return s.use(k)
}

func (s *Service) use(k *ecdsa.PrivateKey) error {
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return err
	}
	s.key, s.public = k, base64.RawURLEncoding.EncodeToString(pub)
	return nil
}

func (s *Service) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.opts.AtRestKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) seal(plain []byte) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, plain, []byte("molo_push_vapid")), nil
}

func (s *Service) open(enc []byte) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	if len(enc) < a.NonceSize() {
		return nil, errors.New("push: ciphertext too short")
	}
	return a.Open(nil, enc[:a.NonceSize()], enc[a.NonceSize():], []byte("molo_push_vapid"))
}

// PublicKey is the VAPID application server key, base64url.
func (s *Service) PublicKey() string { return s.public }

func decodeKey(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(s), "="))
}

func (s *Service) checkEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || len(raw) > 2048 || u.User != nil {
		return nil, fmt.Errorf("%w: endpoint", ErrInvalid)
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !s.opts.AllowHTTP) {
		return nil, fmt.Errorf("%w: endpoint must be https", ErrInvalid)
	}
	return u, nil
}

func (s *Service) Subscribe(ctx context.Context, in SubscribeInput) (Browser, error) {
	if _, err := s.checkEndpoint(in.Endpoint); err != nil {
		return Browser{}, err
	}
	p256dh, err := decodeKey(in.P256dh)
	if err != nil {
		return Browser{}, fmt.Errorf("%w: p256dh", ErrInvalid)
	}
	if _, err := ecdh.P256().NewPublicKey(p256dh); err != nil {
		return Browser{}, fmt.Errorf("%w: p256dh is not a P-256 key", ErrInvalid)
	}
	auth, err := decodeKey(in.Auth)
	if err != nil || len(auth) != 16 {
		return Browser{}, fmt.Errorf("%w: auth is 16 bytes", ErrInvalid)
	}
	label := strings.Join(strings.Fields(in.Label), " ")
	if utf8.RuneCountInString(label) > maxLabel {
		label = string([]rune(label)[:maxLabel])
	}
	if label == "" {
		label = "Browser"
	}
	s.subMu.Lock()
	defer s.subMu.Unlock()
	n, err := s.opts.DB.CountPushSubscriptions(ctx)
	if err != nil {
		return Browser{}, err
	}
	known := false
	if n >= MaxSubscriptions {
		list, err := s.opts.DB.ListPushSubscriptions(ctx)
		if err != nil {
			return Browser{}, err
		}
		for _, r := range list {
			known = known || r.Endpoint == in.Endpoint
		}
		if !known {
			return Browser{}, ErrFull
		}
	}
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	row, err := s.opts.DB.UpsertPushSubscription(ctx, db.UpsertPushSubscriptionParams{
		ID: "ps_" + hex.EncodeToString(idb), Endpoint: in.Endpoint, P256dh: p256dh, Auth: auth, Label: label, CreatedAt: s.opts.Now().UTC(),
	})
	if err != nil {
		return Browser{}, err
	}
	return view(row), nil
}

func view(r db.PushSubscription) Browser {
	return Browser{ID: r.ID, Endpoint: r.Endpoint, Label: r.Label, CreatedAt: r.CreatedAt.UTC(), SentAt: r.SentAt, Failures: r.Failures}
}

func (s *Service) List(ctx context.Context) ([]Browser, error) {
	rows, err := s.opts.DB.ListPushSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Browser, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r))
	}
	return out, nil
}

// Unsubscribe drops a subscription by id or by endpoint.
func (s *Service) Unsubscribe(ctx context.Context, id, endpoint string) error {
	var n int64
	var err error
	if id != "" {
		n, err = s.opts.DB.DeletePushSubscription(ctx, id)
	} else {
		n, err = s.opts.DB.DeletePushSubscriptionByEndpoint(ctx, endpoint)
	}
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

type Delivery struct {
	Sent    int `json:"sent"`
	Dropped int `json:"dropped" doc:"subscriptions the push service no longer knows, removed"`
	Failed  int `json:"failed"`
}

func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// Send delivers m to every subscription and waits for the push services.
func (s *Service) Send(ctx context.Context, m Message) (Delivery, error) {
	m.Title, m.Body = clipText(m.Title, MaxTitle), clipText(m.Body, MaxBody)
	payload, err := json.Marshal(m)
	if err != nil {
		return Delivery{}, err
	}
	rows, err := s.opts.DB.ListPushSubscriptions(ctx)
	if err != nil {
		return Delivery{}, err
	}
	var res Delivery
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, r := range rows {
		wg.Go(func() {
			outcome := s.sendOne(ctx, r, payload, m.Kind)
			mu.Lock()
			defer mu.Unlock()
			switch outcome {
			case sent:
				res.Sent++
			case dropped:
				res.Dropped++
			default:
				res.Failed++
			}
		})
	}
	wg.Wait()
	return res, nil
}

type outcome int

const (
	sent outcome = iota
	dropped
	failed
)

func (s *Service) sendOne(ctx context.Context, r db.PushSubscription, payload []byte, kind string) outcome {
	status, err := s.deliver(ctx, r, payload, kind)
	ctx = context.WithoutCancel(ctx)
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		_, _ = s.opts.DB.DeletePushSubscription(ctx, r.ID)
		return dropped
	case err != nil:
		s.opts.Logger.Warn("web push", "subscription", r.ID, "status", status, "err", err)
		if r.Failures+1 >= maxFailures && status >= 400 && status < 500 {
			_, _ = s.opts.DB.DeletePushSubscription(ctx, r.ID)
			return dropped
		}
		_ = s.opts.DB.MarkPushFailed(ctx, r.ID)
		return failed
	}
	now := s.opts.Now().UTC()
	_ = s.opts.DB.MarkPushSent(ctx, db.MarkPushSentParams{SentAt: &now, ID: r.ID})
	return sent
}

// Notify sends m in the background; Wait waits for the sends in flight.
func (s *Service) Notify(m Message) {
	s.wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*sendTimeout)
		defer cancel()
		if _, err := s.Send(ctx, m); err != nil {
			s.opts.Logger.Warn("web push", "kind", m.Kind, "err", err)
		}
	})
}

func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) deliver(ctx context.Context, r db.PushSubscription, payload []byte, kind string) (int, error) {
	u, err := s.checkEndpoint(r.Endpoint)
	if err != nil {
		return 0, err
	}
	body, err := Encrypt(payload, r.P256dh, r.Auth, nil, nil)
	if err != nil {
		return 0, err
	}
	token, err := s.vapid(u.Scheme + "://" + u.Host)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "3600")
	urgency := "normal"
	if kind == KindApproval || kind == KindPrompt {
		urgency = "high"
	}
	req.Header.Set("Urgency", urgency)
	req.Header.Set("Authorization", "vapid t="+token+", k="+s.public)
	resp, err := s.opts.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, fmt.Errorf("push service answered %s", resp.Status)
	}
	return resp.StatusCode, nil
}

func (s *Service) vapid(audience string) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": audience, "exp": s.opts.Now().Add(ttl).Unix(), "sub": s.opts.Subject,
	}).SignedString(s.key)
}
