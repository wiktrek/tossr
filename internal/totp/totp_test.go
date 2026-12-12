package totp

import (
	"testing"
	"time"
)

// RFC 6238 appendix B (SHA-1), last six digits.
func TestRFCVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := Code(secret, uint64(at/Step)); got != want {
			t.Errorf("t=%d: got %s, want %s", at, got, want)
		}
		step, ok := Match(secret, want, 0, time.Unix(at, 0))
		if !ok || step != at/Step {
			t.Errorf("t=%d: Match = %d, %v", at, step, ok)
		}
		if _, ok := Match(secret, want, at/Step, time.Unix(at, 0)); ok {
			t.Errorf("t=%d: a used code matched again", at)
		}
	}
}
