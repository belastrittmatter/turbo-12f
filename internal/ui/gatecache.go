package ui

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// gateCache keeps the release gate computed for a repository until something it was computed from changes. The gate
// reads every conversation's log, the release ledger (checks, sign-offs, holds) and the repository's staging tree, so
// its stamp is: the stamp of every conversation, the ledger's stamp and the repository's staging refs. A gate whose
// stamp differs is computed again; the stamp is the authority, never the age.
type gateCache struct {
	mu sync.Mutex
	m  map[string]cachedGate
}

type cachedGate struct {
	stamp string
	entry gateEntry
}

func (c *gateCache) get(key, stamp string) (gateEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g, ok := c.m[key]
	return g.entry, ok && g.stamp == stamp
}

func (c *gateCache) put(key, stamp string, e gateEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cachedGate{}
	}
	c.m[key] = cachedGate{stamp, e}
}

// ledgerStamp changes whenever any release ledger changes: a check is saved, a sign-off or a hold is logged.
func (s *Server) ledgerStamp() string {
	row, err := s.Home.DB.QueryRow(s.ctx(), `
SELECT (SELECT coalesce(max(id), 0) FROM log_entries WHERE starts_with(stream, 'release:'))::text || '/' ||
       (SELECT coalesce(sum(rev), 0)::text || ':' || count(*)::text FROM documents WHERE kind = $1)`, release.ChecksKind)
	if err != nil {
		return ""
	}
	var stamp string
	if row.Scan(&stamp) != nil {
		return ""
	}
	return stamp
}

// convsStamp folds the stamps of every conversation into one value.
func convsStamp(convs []uistate.Conversation) string {
	h := sha256.New()
	for _, c := range convs {
		fmt.Fprintf(h, "%s:%d:%d:%d:%d;", c.ID, c.Stamp.Seq, c.Stamp.ModNano, c.Stamp.StateRev, c.Stamp.StateAt)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// gateStamp is the stamp of one repository's gate, or "" when it cannot be vouched for (no ledger stamp, a repository
// that is not on this machine's disk, a cloud server). The gate reads the tree of the project's staging branch, whose
// name is in the project's own configuration, so the stamp holds that name and the state of that branch's ref (and of
// packed-refs, where a ref lives after `git gc`), together with the configuration's own stamp.
func (s *Server) gateStamp(ledger, convs, repo string) string {
	if s.Cloud != nil || ledger == "" || repo == "" {
		return ""
	}
	p, err := statProject(repo)
	if err != nil || p.gitDir == "" {
		return ""
	}
	cfg, _, err := project.LoadRepo(repo)
	if err != nil {
		return ""
	}
	branch := cmp.Or(cfg.Branches.Staging, project.DefaultStagingBranch)
	ref, _ := statFile(filepath.Join(p.gitDir, "refs", "heads", filepath.FromSlash(branch)))
	if !ref.exists && !p.packed.exists {
		return ""
	}
	return fmt.Sprintf("%s|%s|%v|%s|%v", ledger, convs, p, branch, ref)
}
