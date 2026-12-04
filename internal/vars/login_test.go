package vars

import (
	"encoding/base32"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTOTPVectors(t *testing.T) {
	keys := map[string]string{
		"SHA1":   "12345678901234567890",
		"SHA256": "12345678901234567890123456789012",
		"SHA512": "1234567890123456789012345678901234567890123456789012345678901234",
	}
	tests := []struct {
		at   int64
		alg  string
		code string
	}{
		{59, "SHA1", "94287082"},
		{59, "SHA256", "46119246"},
		{59, "SHA512", "90693936"},
		{1111111109, "SHA1", "07081804"},
		{1111111109, "SHA256", "68084774"},
		{1111111109, "SHA512", "25091201"},
		{1111111111, "SHA1", "14050471"},
		{1111111111, "SHA256", "67062674"},
		{1111111111, "SHA512", "99943326"},
		{1234567890, "SHA1", "89005924"},
		{1234567890, "SHA256", "91819424"},
		{1234567890, "SHA512", "93441116"},
		{2000000000, "SHA1", "69279037"},
		{2000000000, "SHA256", "90698825"},
		{2000000000, "SHA512", "38618901"},
		{20000000000, "SHA1", "65353130"},
		{20000000000, "SHA256", "77737706"},
		{20000000000, "SHA512", "47863826"},
	}
	for _, tt := range tests {
		seed := base32.StdEncoding.EncodeToString([]byte(keys[tt.alg]))
		uri := "otpauth://totp/Example:me?secret=" + strings.TrimRight(seed, "=") + "&digits=8&period=30&algorithm=" + tt.alg
		tp, err := ParseTOTP(uri)
		if err != nil {
			t.Fatal(err)
		}
		if got := tp.Code(time.Unix(tt.at, 0)); got != tt.code {
			t.Errorf("%s at %d = %s, want %s", tt.alg, tt.at, got, tt.code)
		}
	}
	tp, err := ParseTOTP("gezd gnbv gy3t qojq gezd gnbv gy3t qojq")
	if err != nil || tp.Digits != 6 || tp.Code(time.Unix(59, 0)) != "287082" {
		t.Fatalf("bare seed: %+v %v", tp, err)
	}
	if until := tp.ValidUntil(time.Unix(59, 0)); until.Unix() != 60 {
		t.Fatalf("valid until %v", until)
	}
	for _, bad := range []string{"", "not base32!", "otpauth://hotp/x?secret=GEZDGNBVGY3TQOJQ", "otpauth://totp/x?secret=GEZDGNBVGY3TQOJQGEZA&algorithm=MD5", "otpauth://totp/x?secret=GEZDGNBVGY3TQOJQGEZA&digits=4"} {
		if _, err := ParseTOTP(bad); err == nil {
			t.Errorf("ParseTOTP(%q) accepted", bad)
		}
	}
}

func TestParseCSV(t *testing.T) {
	tests := []struct {
		name     string
		csv      string
		format   string
		logins   []Login
		skipped  int
		parseErr bool
	}{
		{
			name: "bitwarden",
			csv: "folder,favorite,type,name,notes,fields,reprompt,login_uri,login_username,login_password,login_totp\n" +
				",,login,GastroMarket,hi,,0,\"https://gm.example.dev/login,androidapp://com.example.gm\",me@example.dev,pa55word,JBSWY3DPEHPK3PXP\n" +
				",,note,Secure note,body,,0,,,,\n" +
				",,login,Empty,,,0,,me,,\n",
			format:  "bitwarden",
			logins:  []Login{{Title: "GastroMarket", Username: "me@example.dev", Password: "pa55word", TOTP: "JBSWY3DPEHPK3PXP", Notes: "hi", Apps: []string{"com.example.gm"}, Sites: []string{"https://gm.example.dev"}}},
			skipped: 2,
		},
		{
			name:   "1password",
			csv:    "Title,Url,Username,Password,OTPAuth,Favorite,Archived,Tags,Notes\nBank,https://bank.example.dev/,owner,s3cret-pass,otpauth://totp/Bank?secret=JBSWY3DPEHPK3PXP,false,false,,\n",
			format: "1password",
			logins: []Login{{Title: "Bank", Username: "owner", Password: "s3cret-pass", TOTP: "otpauth://totp/Bank?secret=JBSWY3DPEHPK3PXP", Sites: []string{"https://bank.example.dev"}}},
		},
		{
			name:   "chrome",
			csv:    "\xef\xbb\xbfname,url,username,password,note\n,https://shop.example.dev/account,me,hunter22,\nApp,android://abc@com.example.shop/,me,hunter33,x\n",
			format: "chrome",
			logins: []Login{
				{Title: "shop.example.dev", Username: "me", Password: "hunter22", Sites: []string{"https://shop.example.dev"}},
				{Title: "App", Username: "me", Password: "hunter33", Notes: "x", Apps: []string{"com.example.shop"}},
			},
		},
		{name: "no password column", csv: "name,url\na,b\n", parseErr: true},
		{name: "empty", csv: "", parseErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			format, rows, skipped, err := ParseCSV([]byte(tt.csv))
			if (err != nil) != tt.parseErr {
				t.Fatalf("err = %v", err)
			}
			if tt.parseErr {
				return
			}
			if format != tt.format || len(skipped) != tt.skipped || len(rows) != len(tt.logins) {
				t.Fatalf("format %s, rows %+v, skipped %+v", format, rows, skipped)
			}
			for i, r := range rows {
				w := tt.logins[i]
				if r.Login.Title != w.Title || r.Login.Username != w.Username || r.Login.Password != w.Password || r.Login.TOTP != w.TOTP ||
					r.Login.Notes != w.Notes || !slices.Equal(r.Login.Apps, w.Apps) || !slices.Equal(r.Login.Sites, w.Sites) {
					t.Errorf("row %d = %+v, want %+v", i, r.Login, w)
				}
			}
		})
	}
}

func TestLogins(t *testing.T) {
	d := memDB(t)
	s := newStore(t, d, keyA)
	ctx := t.Context()
	totp := "JBSWY3DPEHPK3PXP"
	notes := "recovery: 1111"
	v, err := s.PutLogin(ctx, LoginInput{
		Name: "GM_ACCOUNT", Title: "GastroMarket", Username: "me@example.dev", Password: "pa55word-gm", TOTP: &totp, Notes: &notes,
		Apps: []string{"com.example.gm"}, Sites: []string{"gm.example.dev/login"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != KindLogin || v.Login == nil || !v.Login.HasTOTP || v.Login.Sites[0] != "https://gm.example.dev" || v.Value != "" {
		t.Fatalf("put = %+v %+v", v, v.Login)
	}
	if got := s.Mask("typed pa55word-gm and seed " + totp); got != "typed *** and seed ***" {
		t.Fatalf("mask = %q", got)
	}
	if _, err := s.PutLogin(ctx, LoginInput{Name: "GM_ACCOUNT", Title: "GastroMarket 2", Username: "me@example.dev"}); err != nil {
		t.Fatal(err)
	}
	l, err := s.Login(ctx, "gm-promo", "GM_ACCOUNT")
	if err != nil || l.Password != "pa55word-gm" || l.TOTP != totp || l.Notes != notes || l.Title != "GastroMarket 2" {
		t.Fatalf("kept fields: %+v %v", l, err)
	}
	empty := ""
	if _, err := s.PutLogin(ctx, LoginInput{Name: "GM_ACCOUNT", Title: "GastroMarket", TOTP: &empty}); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.LoginAt(ctx, "", "GM_ACCOUNT"); l.TOTP != "" || l.Notes != notes {
		t.Fatalf("cleared totp: %+v", l)
	}
	for _, in := range []LoginInput{
		{Name: "NEW", Title: "x"},
		{Name: "NEW", Title: "x", Password: "abc"},
		{Name: "NEW", Title: "", Password: "abcd"},
		{Name: "NEW", Title: "x", Password: "abcd", Apps: []string{"not a package"}},
		{Name: "NEW", Title: "x", Password: "abcd", Sites: []string{"ftp://x"}},
		{Name: "NEW", Title: "x", Password: "abcd", TOTP: new("nope!")},
		{Name: "lower", Title: "x", Password: "abcd"},
	} {
		if _, err := s.PutLogin(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("PutLogin(%+v) = %v", in, err)
		}
	}
	if _, err := s.Login(ctx, "", "MISSING"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.Put(ctx, Input{Name: "CITY", Kind: KindVar, Value: "Riga"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "", "CITY"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("var as login: %v", err)
	}

	res, err := s.Import(ctx, []byte("name,url,username,password,note\nGastroMarket,https://gm.example.dev,me,another-pass,\nShort,https://x.example.dev,me,abc,\n1Shop,,me,shop-pass,\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "chrome" || !slices.Equal(res.Imported, []string{"GASTROMARKET", "LOGIN_1SHOP"}) || len(res.Skipped) != 1 || res.Skipped[0].Line != 3 {
		t.Fatalf("import = %+v", res)
	}
	if s.Mask("another-pass") != Masked {
		t.Fatal("imported password not masked")
	}
	res, _ = s.Import(ctx, []byte("name,url,username,password\nGastroMarket,,me,third-pass\n"))
	if !slices.Equal(res.Imported, []string{"GASTROMARKET_2"}) {
		t.Fatalf("second import = %+v", res)
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range list {
		if v.Kind == KindLogin && (v.Login == nil || v.Value != "") {
			t.Fatalf("listed %+v", v)
		}
	}

	rekeyed := newStore(t, d, keyB)
	if _, err := rekeyed.Login(ctx, "", "GM_ACCOUNT"); !errors.Is(err, ErrSealed) {
		t.Fatalf("other key: %v", err)
	}
	if _, err := Rekey(ctx, d, keyA, keyB); err != nil {
		t.Fatal(err)
	}
	rekeyed = newStore(t, d, keyB)
	if l, err := rekeyed.Login(ctx, "", "GM_ACCOUNT"); err != nil || l.Password != "pa55word-gm" {
		t.Fatalf("rekeyed: %+v %v", l, err)
	}
}

func TestLoginCode(t *testing.T) {
	l := Login{Title: "x", TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}
	code, until, err := l.Code(time.Unix(59, 0))
	if err != nil || code != "287082" || until.Unix() != 60 {
		t.Fatalf("code %s until %v: %v", code, until, err)
	}
	if _, _, err := (Login{Title: "x"}).Code(time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no totp: %v", err)
	}
}

func TestNameFor(t *testing.T) {
	for in, want := range map[string]string{
		"GitHub (work)": "GITHUB_WORK", "gm.example.dev": "GM_EXAMPLE_DEV", "1Password": "LOGIN_1PASSWORD", "Почта": "LOGIN_", "  a  ": "A",
	} {
		got := NameFor(in)
		if want == "LOGIN_" {
			want = "LOGIN"
		}
		if got != want || !ValidName(got) {
			t.Errorf("NameFor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRequests(t *testing.T) {
	s := newStore(t, memDB(t), keyA)
	ctx := t.Context()
	r, err := s.Ask(ctx, RequestInput{Name: "GM_ACCOUNT", Kind: KindLogin, Why: "sign in to GastroMarket", Apps: []string{"com.example.gm"}, Sites: []string{"https://gm.example.dev/x"}, By: "Claude"})
	if err != nil || r.Sites[0] != "https://gm.example.dev" || r.RequestedBy != "Claude" {
		t.Fatalf("ask = %+v %v", r, err)
	}
	if _, err := s.Ask(ctx, RequestInput{Script: "gm-promo", Name: "CITY", Kind: KindVar, Why: "the store's city"}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []RequestInput{
		{Name: "X", Kind: KindVar},
		{Name: "X", Kind: "env", Why: "w"},
		{Name: "X", Kind: KindVar, Why: "w", Apps: []string{"com.example.app"}},
		{Name: "x", Kind: KindVar, Why: "w"},
	} {
		if _, err := s.Ask(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("Ask(%+v) = %v", in, err)
		}
	}
	if _, err := s.PutLogin(ctx, LoginInput{Name: "GM_ACCOUNT", Title: "GM", Password: "pa55word"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, Input{Name: "CITY", Kind: KindVar, Value: "Riga"}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Requests(ctx)
	if len(list) != 1 || list[0].Script != "gm-promo" {
		t.Fatalf("after put: %+v", list)
	}
	if err := s.Dismiss(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Dismiss(ctx, list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dismiss twice: %v", err)
	}

	first, err := s.Ask(ctx, RequestInput{Name: "SHOP", Kind: KindLogin, Why: "sign in"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range maxRequests - 1 {
		if _, err := s.Ask(ctx, RequestInput{Name: fmt.Sprintf("FILL_%d", i), Kind: KindVar, Why: "fill"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Ask(ctx, RequestInput{Name: "ONE_MORE", Kind: KindVar, Why: "w"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("over the limit: %v", err)
	}
	again, err := s.Ask(ctx, RequestInput{Name: "SHOP", Kind: KindLogin, Why: "sign in to the shop"})
	if err != nil || again.ID != first.ID {
		t.Fatalf("refresh at the limit = %+v %v, want id %s", again, err, first.ID)
	}
	if _, err := s.Import(ctx, []byte("name,url,username,password\nShop,,me,shop-pass\n")); err != nil {
		t.Fatal(err)
	}
	list, _ = s.Requests(ctx)
	if len(list) != maxRequests-1 || slices.ContainsFunc(list, func(r ValueRequest) bool { return r.Name == "SHOP" }) {
		t.Fatalf("import did not answer the request: %d left", len(list))
	}
}
