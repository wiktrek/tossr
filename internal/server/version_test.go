package server

import "testing"

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.2.0", "v1.1.9", true},
		{"v1.2.0", "v1.2.0", false},
		{"v1.2.0", "v1.2.0-3-gabc-dirty", false},
		{"v1.3", "1.2.9", true},
		{"v2.0.0", "dev", false},
		{"v0.9.0", "v1.0.0", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestConstVersion(t *testing.T) {
	if v := constVersion("package version\n\nconst Version = \"0.0.1\"\n"); v != "0.0.1" {
		t.Fatalf("got %q", v)
	}
}
