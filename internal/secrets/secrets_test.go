package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "phrase")
	if err := os.WriteFile(file, []byte("  from file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOLO_TEST_SECRET", "from env")
	tests := []struct {
		in, want string
		ref, ok  bool
	}{
		{"literal words", "literal words", false, true},
		{"env:MOLO_TEST_SECRET", "from env", true, true},
		{"env:MOLO_TEST_MISSING", "", true, false},
		{"file:" + file, "from file", true, true},
		{"file:" + filepath.Join(dir, "missing"), "", true, false},
		{"file:" + empty, "", true, false},
		{"openbao:secret/molo#identity", "", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if IsRef(tt.in) != tt.ref {
				t.Fatalf("IsRef = %v", !tt.ref)
			}
			got, err := Resolve(tt.in)
			if (err == nil) != tt.ok || got != tt.want {
				t.Fatalf("Resolve = %q, %v", got, err)
			}
		})
	}
}
