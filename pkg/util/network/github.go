package network

import (
	"fmt"
	"net/http"
	neturl "net/url"
	"regexp"
	"strings"

	"github.com/burmilla/os/pkg/log"
)

// raw.githubusercontent.com caches files for 5 minutes and ignores both
// no-cache request headers and query strings, so right after a push a
// branch URL such as
//
//	https://raw.githubusercontent.com/burmilla/os-services/v3.0.x/index.yml
//
// can still return the old file. The same file addressed by commit ID
// (.../os-services/<commit>/index.yml) can never change, and a new commit
// gives a new URL that the CDN has not cached yet. To get fresh content we
// therefore ask the GitHub API once for the branch's current commit and
// download files by commit ID. Cache entries keep the branch URL as key.

const githubRawHost = "raw.githubusercontent.com"

var commitIDPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

type githubRawURL struct {
	owner, repo, ref, path string
}

// parseGitHubRawURL splits https://raw.githubusercontent.com/OWNER/REPO/REF/PATH.
// REF must not contain slashes.
func parseGitHubRawURL(location string) (githubRawURL, bool) {
	u, err := neturl.Parse(location)
	if err != nil || u.Host != githubRawHost {
		return githubRawURL{}, false
	}
	parts := strings.SplitN(strings.TrimPrefix(u.EscapedPath(), "/"), "/", 4)
	if len(parts) != 4 {
		return githubRawURL{}, false
	}
	for _, p := range parts {
		if p == "" {
			return githubRawURL{}, false
		}
	}
	return githubRawURL{owner: parts[0], repo: parts[1], ref: parts[2], path: parts[3]}, true
}

func (g githubRawURL) withRef(ref string) string {
	return fmt.Sprintf("https://%s/%s/%s/%s/%s", githubRawHost, g.owner, g.repo, ref, g.path)
}

// commitResolver maps GitHub raw branch URLs to commit URLs, looking up
// each repository/branch at most once so that refreshing many files costs
// a single GitHub API call (unauthenticated calls are limited to 60/hour).
type commitResolver struct {
	commits map[string]string // "owner/repo@ref" -> commit ID, "" if the lookup failed
	lookup  func(owner, repo, ref string) (string, error)
}

func newCommitResolver() *commitResolver {
	return &commitResolver{commits: map[string]string{}, lookup: lookupGitHubCommit}
}

// freshURL returns a URL for location that the CDN does not serve stale.
// It returns location unchanged for non-GitHub URLs, URLs already pinned to
// a commit, and when the commit lookup fails.
func (r *commitResolver) freshURL(location string) string {
	g, ok := parseGitHubRawURL(location)
	if !ok || commitIDPattern.MatchString(g.ref) {
		return location
	}
	key := g.owner + "/" + g.repo + "@" + g.ref
	commit, seen := r.commits[key]
	if !seen {
		var err error
		commit, err = r.lookup(g.owner, g.repo, g.ref)
		if err != nil {
			log.Warnf("Failed to look up the current commit of %s, files from it may be up to 5 minutes old: %v", key, err)
			commit = ""
		}
		r.commits[key] = commit
	}
	if commit == "" {
		return location
	}
	return g.withRef(commit)
}

// lookupGitHubCommit returns the commit ID that ref currently points to.
func lookupGitHubCommit(owner, repo, ref string) (string, error) {
	header := http.Header{}
	header.Set("Accept", "application/vnd.github.sha")
	api := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits/%s", owner, repo, ref)
	body, err := loadFromNetwork(api, header)
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(string(body))
	if !commitIDPattern.MatchString(commit) {
		return "", fmt.Errorf("unexpected response from %s", api)
	}
	return commit, nil
}
