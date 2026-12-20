package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var refNamePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]*$`)

// Refs lists a repository's branches and tags.
type Refs struct {
	Default  string   `json:"default"`
	Branches []string `json:"branches"`
	Tags     []string `json:"tags"`
}

// ParseRef normalizes a requested commit, branch or tag. A lowercase hex commit
// is returned as-is; "refs/heads/" and "origin/" prefixes are stripped from
// names. Anything git would not accept as a branch is rejected before a fetch.
func ParseRef(value string) (string, error) {
	ref := strings.TrimSpace(value)
	ref = strings.TrimPrefix(ref, "refs/heads/")
	ref = strings.TrimPrefix(ref, "origin/")
	if ref == "" {
		return "", fmt.Errorf("ref: empty")
	}
	if shaPattern.MatchString(ref) {
		return ref, nil
	}
	if len(ref) > 255 || !refNamePattern.MatchString(ref) || ref == "HEAD" ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return "", fmt.Errorf("ref %q is not a branch, tag or commit", value)
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "" || part == "." || part == ".." ||
			strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return "", fmt.Errorf("ref %q is not a branch, tag or commit", value)
		}
	}
	return ref, nil
}

// ParseBranch accepts a default branch name and rejects commits.
func ParseBranch(value string) (string, error) {
	name, err := ParseRef(value)
	if err != nil {
		return "", err
	}
	if shaPattern.MatchString(name) {
		return "", fmt.Errorf("branch %q must name a branch, not a commit", value)
	}
	return name, nil
}

// Refs lists the mirror's branches and tags. The mirror is created and fetched
// when missing, and refetched when refresh is set.
func (w *Workspace) Refs(ctx context.Context, url string, auth Auth, def string, refresh bool) (Refs, error) {
	id := w.repoID(url)
	mu := w.repos.get(id)
	mu.Lock()
	defer mu.Unlock()

	mirror := w.mirror(id)
	_, statErr := os.Stat(mirror)
	if os.IsNotExist(statErr) || refresh {
		if err := os.MkdirAll(filepath.Dir(mirror), 0755); err != nil {
			return Refs{}, fmt.Errorf("workspace: create mirror dir: %w", err)
		}
		if os.IsNotExist(statErr) {
			if err := git(ctx, w.Root, "init", "--bare", mirror); err != nil {
				return Refs{}, fmt.Errorf("workspace: init mirror: %w", err)
			}
		}
		if err := w.fetch(ctx, mirror, url, auth); err != nil {
			return Refs{}, err
		}
	}

	branches, err := refNames(ctx, w.Root, mirror, "refs/remotes/origin", 3)
	if err != nil {
		return Refs{}, err
	}
	tags, err := refNames(ctx, w.Root, mirror, "refs/tags", 2)
	if err != nil {
		return Refs{}, err
	}
	return Refs{Default: def, Branches: branches, Tags: tags}, nil
}

func refNames(ctx context.Context, dir, mirror, prefix string, strip int) ([]string, error) {
	out, err := gitOut(ctx, dir, "-C", mirror, "for-each-ref",
		fmt.Sprintf("--format=%%(refname:strip=%d)", strip), prefix)
	if err != nil {
		return nil, fmt.Errorf("workspace: list %s: %w", prefix, err)
	}
	names := []string{}
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || name == "HEAD" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
