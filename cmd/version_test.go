package cmd

import "testing"

func TestVersionWithRevision(t *testing.T) {
	tests := []struct {
		name     string
		version  string
		revision string
		want     string
	}{
		{"dev build", "dev", "0123456789abcdef", "dev-0123456"},
		{"dev build without vcs info", "dev", "", "dev"},
		{"release build", "1.2.3", "0123456789abcdef", "1.2.3"},
		{"short revision", "dev", "abc", "dev-abc"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := versionWithRevision(test.version, test.revision); got != test.want {
				t.Fatalf("versionWithRevision(%q, %q) = %q, want %q", test.version, test.revision, got, test.want)
			}
		})
	}
}
