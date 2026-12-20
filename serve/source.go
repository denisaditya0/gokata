package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"

	"github.com/denisaditya0/gokata/workspace"
)

// SourceStatus reports the checkout a dev server builds from.
type SourceStatus struct {
	Head  string `json:"head"`
	Key   string `json:"key"`
	Dirty bool   `json:"dirty"`
}

// SourceService exposes dev rebuild state. It is nil outside --dev mode and
// requires a local repository path.
type SourceService struct {
	Workspace *workspace.Workspace
	Repo      string
	SuitePkg  string
	Salt      string // per-process salt so the public key is not a content hash oracle
}

func opaqueKey(salt, key string) string {
	sum := sha256.Sum256([]byte(salt + "|" + key))
	return hex.EncodeToString(sum[:8])
}

func (s *SourceService) status(ctx context.Context) (SourceStatus, error) {
	head, err := workspace.Head(ctx, s.Repo)
	if err != nil {
		return SourceStatus{}, err
	}
	key, err := s.Workspace.SourceKey(ctx, s.Repo)
	if err != nil {
		return SourceStatus{}, err
	}
	if len(head) > 12 {
		head = head[:12]
	}
	dirty, err := s.Workspace.Dirty(ctx, s.Repo)
	return SourceStatus{Head: head, Key: opaqueKey(s.Salt, key), Dirty: dirty}, err
}

func (s *SourceService) rebuild(ctx context.Context) error {
	_, err := s.Workspace.DevBinary(ctx, s.Repo, s.Repo, s.SuitePkg)
	return err
}

func (s *Server) getSourceStatus(w http.ResponseWriter, r *http.Request) {
	if s.Source == nil {
		http.NotFound(w, r)
		return
	}
	status, err := s.Source.status(r.Context())
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// sameOriginWrite rejects cross-site browser writes. Non-browser callers with
// no Origin/Referer/Fetch-Site header are allowed (CLI, curl, MCP).
func sameOriginWrite(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host != r.Host {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func (s *Server) postSourceRebuild(w http.ResponseWriter, r *http.Request) {
	if s.Source == nil {
		http.NotFound(w, r)
		return
	}
	if !sameOriginWrite(r) {
		http.Error(w, "serve: cross-origin rebuild rejected", http.StatusForbidden)
		return
	}
	if ok, wait := s.limits.allowRebuild(); !ok {
		writeRateLimited(w, wait, "serve: rebuild rate limit exceeded")
		return
	}
	if err := s.Source.rebuild(r.Context()); err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"rebuilt": true})
}
