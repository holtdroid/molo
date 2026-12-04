package studio_test

import (
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/studio"
)

func script(name string, stages ...string) string {
	var calls strings.Builder
	for _, s := range stages {
		calls.WriteString("  await stage(" + s + ", {})\n")
	}
	return `export const meta = { name: "` + name + `" } as const satisfies Meta

// Runs its stages in order
export async function run() {
` + calls.String() + `}
`
}

func mustSave(t *testing.T, s *studio.Studio, slug, src string) studio.SaveResult {
	t.Helper()
	res, err := s.Save(studio.SaveInput{Slug: slug, Files: map[string]string{"main.ts": src}, Note: "save " + slug})
	if err != nil || !res.Saved {
		t.Fatalf("save %s: %+v, %v", slug, res.Diagnostics, err)
	}
	return res
}

func TestStageChecks(t *testing.T) {
	s := open(t)
	mustSave(t, s, "login", script("Login"))
	mustSave(t, s, "c", script("C", `"login"`))
	mustSave(t, s, "b", script("B", `"c"`))
	mustSave(t, s, "a", script("A", `"b"`))
	if res := mustSave(t, s, "promo", script("Promo", `"login"`, `"login"`)); strings.Join(res.Meta.Stages, ",") != "login" {
		t.Fatalf("stages %v", res.Meta.Stages)
	}
	tests := []struct {
		name, slug, src, want string
	}{
		{"not a literal", "x", script("X", "slugVar"), "string literal"},
		{"missing script", "x", script("X", `"nope"`), "no such script"},
		{"itself", "x", script("X", `"x"`), "cannot run itself"},
		{"cycle", "c", script("C", `"a"`), "stage cycle"},
		{"too deep", "top", script("Top", `"a"`), "nests 4 levels deep"},
		{"bad slug", "x", script("X", `"Bad Slug"`), "not a script slug"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := s.Save(studio.SaveInput{Slug: tt.slug, Files: map[string]string{"main.ts": tt.src}, Note: "try"})
			if err != nil {
				t.Fatal(err)
			}
			var msgs []string
			for _, d := range res.Diagnostics {
				msgs = append(msgs, d.Message)
			}
			if res.Saved || !strings.Contains(strings.Join(msgs, "|"), tt.want) {
				t.Fatalf("saved %v, diagnostics %q", res.Saved, msgs)
			}
		})
	}
}

func TestChanged(t *testing.T) {
	s := open(t)
	mustSave(t, s, "login", script("Login"))
	approved := mustSave(t, s, "promo", script("Promo", `"login"`)).Rev
	mustSave(t, s, "other", script("Other"))
	if changed, err := s.Changed("promo", approved); err != nil || changed {
		t.Fatalf("an unrelated save changed promo: %v, %v", changed, err)
	}
	mustSave(t, s, "login", script("Login again"))
	if changed, _ := s.Changed("promo", approved); !changed {
		t.Fatal("a staged script's save did not change promo")
	}
	approved = mustSave(t, s, "promo", script("Promo v2", `"login"`)).Rev
	if changed, _ := s.Changed("promo", approved); changed {
		t.Fatal("changed right after the save")
	}
	mustSave(t, s, "promo", script("Promo v3", `"login"`))
	if changed, _ := s.Changed("promo", approved); !changed {
		t.Fatal("a new save did not change promo")
	}
	if changed, _ := s.Changed("promo", "0000000000000000000000000000000000000000"); !changed {
		t.Fatal("an unknown commit counts as unchanged")
	}
}
