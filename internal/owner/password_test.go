package owner

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHashingIsBounded(t *testing.T) {
	tests := []struct {
		name    string
		workers int
		run     func() error
	}{
		{"hash", 8, func() error { _, err := hashPassword("correct horse battery"); return err }},
		{"verify", 8, func() error {
			_, err := verifyPassword("$argon2id$v=19$m=8,t=1,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaA", "x")
			return err
		}},
	}
	orig := idKey
	t.Cleanup(func() { idKey = orig })
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cur, peak atomic.Int32
			idKey = func(_, _ []byte, _, _ uint32, _ uint8, n uint32) []byte {
				c := cur.Add(1)
				for p := peak.Load(); c > p && !peak.CompareAndSwap(p, c); p = peak.Load() {
				}
				time.Sleep(20 * time.Millisecond)
				cur.Add(-1)
				return make([]byte, n)
			}
			var wg sync.WaitGroup
			for range tt.workers {
				wg.Go(func() {
					if err := tt.run(); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if p := peak.Load(); p != MaxHashing {
				t.Fatalf("peak concurrent hashes = %d, want %d", p, MaxHashing)
			}
		})
	}
}
