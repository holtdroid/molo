package moloid

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

var vectors = []struct {
	entropy, mnemonic, trezorSeed, id string
}{
	{
		"00000000000000000000000000000000",
		"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about",
		"c55257c360c07c72029aebc1b53c05ed0362ada38ead3e3e9efa3708e53495531f09a6987599d18264c1e1c92f2cf141630c7a3c4ab7c81b2f001698e7463b04",
		"molo1d3hhc30g5xfqk2xfkj8ynjqzm4hynjqk7qs6lw7knd43mesf3e2qfhyrrp",
	},
	{
		"7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f",
		"legal winner thank year wave sausage worth useful legal winner thank yellow",
		"2e8905819b8723fe2c1d161860e5ee1830318dbf49a83bd451cfb8440c28bd6fa457fe1296106559a3c80937a1c1069be3a3a5bd381ee6260e8d9739fce1f607",
		"molo14xvcj0sm4g84tt58jxrum5t2axs2clmezu0qua908jggmr4l7q5sv9f3dm",
	},
	{
		"ffffffffffffffffffffffffffffffff",
		"zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo wrong",
		"ac27495480225222079d7be181583751e86f571027b0497b5b5d11218e0a8a13332572917f0f8e5a589620c6f15b11c61dee327651a14c34e18231052e48c069",
		"molo1vgmajxm6wlxz4nm39zxcnzjvln2mfx40pwz0j7djk07fgms4e7cszk2p2j",
	},
	{
		"9e885d952ad362caeb4efe34a8e91bd2",
		"ozone drill grab fiber curtain grace pudding thank cruise elder eight picnic",
		"274ddc525802f7c828d8ef7ddbcdc5304e87ac3535913611fbbfa986d0c9e5476c91689f9c8a54fd55bd38606aa6a8595ad213d4c9c9f9aca3fb217069a41028",
		"molo1uvyssfv8y9mwlhjqxn4r4tu0pehtrgt6egxm45r3zyjzh462dhessfjhpk",
	},
}

func TestVectors(t *testing.T) {
	for _, v := range vectors {
		t.Run(v.entropy, func(t *testing.T) {
			entropy, _ := hex.DecodeString(v.entropy)
			m, err := MnemonicFromEntropy(entropy)
			if err != nil || m != v.mnemonic {
				t.Fatalf("mnemonic = %q, %v", m, err)
			}
			seed, err := Seed(m, "TREZOR")
			if err != nil || hex.EncodeToString(seed) != v.trezorSeed {
				t.Fatalf("seed = %x, %v", seed, err)
			}
			id, err := FromMnemonic(m)
			if err != nil {
				t.Fatal(err)
			}
			if id.ID() != v.id || len(id.ID()) != IDLength {
				t.Fatalf("id = %s", id.ID())
			}
			pub, err := ParseID(id.ID())
			if err != nil || !bytes.Equal(pub, id.PublicKey()) {
				t.Fatalf("ParseID = %x, %v", pub, err)
			}
		})
	}
}

func TestParseMnemonic(t *testing.T) {
	tests := []struct {
		name, in, want string
		err            error
	}{
		{"normalizes", "  Abandon abandon\tabandon abandon abandon abandon\nabandon abandon abandon abandon abandon ABOUT ", vectors[0].mnemonic, nil},
		{"too few", "abandon abandon", "", ErrWordCount},
		{"thirteen", vectors[0].mnemonic + " zoo", "", ErrWordCount},
		{"empty", "", "", ErrWordCount},
		{"checksum", strings.Replace(vectors[0].mnemonic, "about", "abandon", 1), "", ErrChecksum},
		{"unknown word", strings.Replace(vectors[0].mnemonic, "about", "molo", 1), "", &UnknownWordError{Position: 12}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseMnemonic(tt.in)
			var uw *UnknownWordError
			switch {
			case errors.As(tt.err, &uw):
				var gotUW *UnknownWordError
				if !errors.As(err, &gotUW) || gotUW.Position != uw.Position {
					t.Fatalf("err = %v", err)
				}
			case !errors.Is(err, tt.err):
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if got != tt.want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestGenerate(t *testing.T) {
	a, err := Generate(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate(nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID() == b.ID() || a.Mnemonic() == b.Mnemonic() {
		t.Fatal("two generated identities are equal")
	}
	again, err := FromMnemonic(a.Mnemonic())
	if err != nil || again.ID() != a.ID() {
		t.Fatalf("round trip = %v, %v", again, err)
	}
	fixed, err := Generate(bytes.NewReader(make([]byte, EntropyBytes)))
	if err != nil || fixed.ID() != vectors[0].id {
		t.Fatalf("fixed = %v, %v", fixed, err)
	}
	if _, err := Generate(bytes.NewReader([]byte{1})); err == nil {
		t.Fatal("short entropy accepted")
	}
}

func TestSignVerify(t *testing.T) {
	id, _ := FromMnemonic(vectors[3].mnemonic)
	other, _ := FromMnemonic(vectors[0].mnemonic)
	sig := id.Sign([]byte("molo"))
	if hex.EncodeToString(sig) != "6d70c4f532a884a8e152c25ff09cebc1137c2917d884d04b14894e31e8ba21135617ec2e3a1807701f39ba37651a7ea22c20ffe756e08ea6ec7126f44a67950f" {
		t.Fatalf("signature = %x", sig)
	}
	tests := []struct {
		name string
		id   string
		msg  []byte
		sig  []byte
		want bool
	}{
		{"valid", id.ID(), []byte("molo"), sig, true},
		{"other message", id.ID(), []byte("milk"), sig, false},
		{"other id", other.ID(), []byte("molo"), sig, false},
		{"bad id", "molo1xyz", []byte("molo"), sig, false},
		{"short signature", id.ID(), []byte("molo"), sig[:10], false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Verify(tt.id, tt.msg, tt.sig); got != tt.want {
				t.Fatalf("Verify = %v", got)
			}
		})
	}
}

func TestParseID(t *testing.T) {
	upper := strings.ToUpper(vectors[0].id)
	foreign, _ := EncodeBech32m("bc", make([]byte, 32))
	short, _ := EncodeBech32m(HRP, make([]byte, 31))
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{"valid", vectors[0].id, true},
		{"upper case", upper, true},
		{"mixed case", "M" + vectors[0].id[1:], false},
		{"typo", vectors[0].id[:20] + "q" + vectors[0].id[21:], false},
		{"other prefix", foreign, false},
		{"short key", short, false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseID(tt.in)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil && !errors.Is(err, ErrInvalidID) {
				t.Fatalf("err = %v, want ErrInvalidID", err)
			}
		})
	}
}

func TestBech32mVectors(t *testing.T) {
	valid := []string{
		"A1LQFN3A",
		"a1lqfn3a",
		"an83characterlonghumanreadablepartthatcontainsthetheexcludedcharactersbioandnumber11sg7hg6",
		"abcdef1l7aum6echk45nj3s0wdvt2fg8x9yrzpqzd3ryx",
		"11llllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllludsr8",
		"split1checkupstagehandshakeupstreamerranterredcaperredlc445v",
		"?1v759aa",
	}
	for _, s := range valid {
		t.Run(s, func(t *testing.T) {
			hrp, data, err := DecodeBech32m(s)
			if err != nil {
				t.Fatal(err)
			}
			again, err := encode5(hrp, data)
			if err != nil || again != strings.ToLower(s) {
				t.Fatalf("re-encoded %q, %v", again, err)
			}
		})
	}
	invalid := []string{
		"\x201xj0phk",
		"\x7f1g6xzxy",
		"\x801vctc34",
		"an84characterslonghumanreadablepartthatcontainsthetheexcludedcharactersbioandnumber11d6pts4",
		"qyrz8wqd2c9m",
		"1qyrz8wqd2c9m",
		"y1b0jsk6g",
		"lt1igcx5c0",
		"in1muywd",
		"mm1crxm3i",
		"au1s5cgom",
		"M1VUXWEZ",
		"16plkw9",
		"1p2gdwpf",
		"a1lqfn3q",
		"abcdef1qpzry9x8gf2tvdw0s3jn54khce6mua7lmqqqxw",
	}
	for _, s := range invalid {
		t.Run("invalid", func(t *testing.T) {
			if _, _, err := DecodeBech32m(s); err == nil {
				t.Fatalf("%q decoded", s)
			}
		})
	}
}

func TestShort(t *testing.T) {
	tests := []struct{ in, want string }{
		{vectors[0].id, "molo1d3hh…yrrp"},
		{"molo1abc", "molo1abc"},
	}
	for _, tt := range tests {
		if got := Short(tt.in); got != tt.want {
			t.Errorf("Short(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
