package network

import (
	"errors"
	"testing"
)

const testCommit = "1e3f43b73d09d75c43d7e0f380005f3b45ab2bc5"

func TestParseGitHubRawURL(t *testing.T) {
	tests := []struct {
		in   string
		want githubRawURL
		ok   bool
	}{
		{"https://raw.githubusercontent.com/burmilla/releases/v3.0.x/releases.yml?current=v3.0.0",
			githubRawURL{"burmilla", "releases", "v3.0.x", "releases.yml"}, true},
		{"https://raw.githubusercontent.com/o/r/master/z/zfs.yml",
			githubRawURL{"o", "r", "master", "z/zfs.yml"}, true},
		{"https://raw.githubusercontent.com/o/r/master", githubRawURL{}, false},
		{"https://example.com/o/r/master/f.yml", githubRawURL{}, false},
	}
	for _, tt := range tests {
		got, ok := parseGitHubRawURL(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("parseGitHubRawURL(%q) = %+v, %v; want %+v, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestFreshURL(t *testing.T) {
	calls := 0
	r := newCommitResolver()
	r.lookup = func(owner, repo, ref string) (string, error) {
		calls++
		if repo == "broken" {
			return "", errors.New("rate limited")
		}
		return testCommit, nil
	}

	tests := []struct{ in, want string }{
		{"https://raw.githubusercontent.com/burmilla/os-services/v3.0.x/index.yml",
			"https://raw.githubusercontent.com/burmilla/os-services/" + testCommit + "/index.yml"},
		{"https://raw.githubusercontent.com/burmilla/os-services/v3.0.x/z/zfs.yml",
			"https://raw.githubusercontent.com/burmilla/os-services/" + testCommit + "/z/zfs.yml"},
		// already pinned to a commit
		{"https://raw.githubusercontent.com/o/r/" + testCommit + "/f.yml",
			"https://raw.githubusercontent.com/o/r/" + testCommit + "/f.yml"},
		// lookup failure falls back to the branch URL
		{"https://raw.githubusercontent.com/o/broken/master/f.yml",
			"https://raw.githubusercontent.com/o/broken/master/f.yml"},
		{"https://raw.githubusercontent.com/o/broken/master/g.yml",
			"https://raw.githubusercontent.com/o/broken/master/g.yml"},
		{"https://example.com/f.yml", "https://example.com/f.yml"},
	}
	for _, tt := range tests {
		if got := r.freshURL(tt.in); got != tt.want {
			t.Errorf("freshURL(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
	// one lookup for os-services@v3.0.x, one (failed) for broken@master
	if calls != 2 {
		t.Errorf("lookup called %d times; want 2", calls)
	}
}
