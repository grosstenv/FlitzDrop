package update

import "testing"

func TestIsNewer(t *testing.T) {
	tests := []struct {
		latest  string
		current string
		want    bool
	}{
		{"v1.2.0", "v1.1.14", true},
		{"1.2.0", "v1.1.14", true},
		{"v1.1.14", "v1.1.14", false},
		{"v1.1.13", "v1.1.14", false},
		{"v2.0.0", "v1.99.99", true},
		{"v1.1.15-rc.1", "v1.1.14", true},
		{"v1.1.14-rc.1", "v1.1.14", false},
	}
	for _, test := range tests {
		got, err := IsNewer(test.latest, test.current)
		if err != nil {
			t.Fatalf("IsNewer(%q, %q): %v", test.latest, test.current, err)
		}
		if got != test.want {
			t.Fatalf("IsNewer(%q, %q) = %v, want %v", test.latest, test.current, got, test.want)
		}
	}
	if _, err := IsNewer("not-a-version", "v1.0.0"); err == nil {
		t.Fatal("expected invalid version error")
	}
}
