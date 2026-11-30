package network

import "testing"

func TestGithubContentsURL(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"https://raw.githubusercontent.com/burmilla/releases/v3.0.x/releases.yml?current=v3.0.0",
			"https://api.github.com/repos/burmilla/releases/contents/releases.yml?ref=v3.0.x", true},
		{"https://raw.githubusercontent.com/o/r/master/dir/f.yml",
			"https://api.github.com/repos/o/r/contents/dir/f.yml?ref=master", true},
		{"https://raw.githubusercontent.com/o/r/master", "", false},
		{"https://example.com/o/r/master/f.yml", "", false},
	}
	for _, tt := range tests {
		got, ok := githubContentsURL(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("githubContentsURL(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
