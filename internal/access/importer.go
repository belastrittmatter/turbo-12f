package access

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("identity", importer.OrderIdentity, importAccess) }

// importAccess loads access/access.json, access/log.jsonl, access/profiles/* and access/notifications/* of an old
// state home. Tokens and sessions are already stored as hashes in the file and are copied as they are. Profiles and
// notification files are named after hash(email), so they are matched to the emails the state knows.
func importAccess(ctx context.Context, e *importer.Env) error {
	var st State
	found, err := e.ReadJSON("access/access.json", &st)
	if err != nil {
		return err
	}
	if found {
		if err := e.Exec(ctx, importStmts(e, st)...); err != nil {
			return err
		}
	}
	if err := e.ImportLog(ctx, logStream, "access/log.jsonl"); err != nil {
		return err
	}
	emails := knownEmails(st)
	for dir, kind := range map[string]string{"profiles": docProfile, "notifications": docNotifications} {
		if err := importDocs(ctx, e, "access/"+dir, kind, emails); err != nil {
			return err
		}
	}
	return nil
}

func importStmts(e *importer.Env, st State) []db.Stmt {
	r := st.rows()
	for id, ss := range r.sessions {
		if _, ok := r.users[ss.Email]; !ok {
			e.Warnf("session of %s has no account, left out", ss.Email)
			delete(r.sessions, id)
		}
	}
	e.Count("users", len(r.users))
	e.Count("tokens", len(r.tokens))
	e.Count("sessions", len(r.sessions))
	e.Count("access requests", len(r.asking))
	e.Count("project team members", len(r.teamLevel))
	e.Count("workspaces", len(r.workspaces))
	e.Count("workspace members", len(r.wsMembers))
	e.Count("testers", len(r.testers))
	var stmts []db.Stmt
	collect := func(_, puts []db.Stmt) { stmts = append(stmts, puts...) }
	collect(diffRows(map[string]User{}, r.users, nil, func(_ string, u User) db.Stmt { return putUser(u) }))
	collect(diffRows(map[string]wsDoc{}, r.workspaces, nil, putWorkspace))
	collect(diffRows(map[pair]memberVal{}, r.wsMembers, nil, putWsMember))
	collect(diffRows(map[string]string{}, r.wsProjects, nil, putWsProject))
	collect(diffRows(map[pair]string{}, r.teamLevel, nil, putTeamLevel))
	collect(diffRows(map[pair]struct{}{}, r.testers, nil, putTester))
	collect(diffRows(map[string]pending{}, r.asking, nil, putAsking))
	collect(diffRows(map[string]token{}, r.tokens, nil, putToken))
	collect(diffRows(map[string]session{}, r.sessions, nil, putSession))
	return stmts
}

func knownEmails(st State) []string {
	set := map[string]struct{}{}
	for _, u := range st.Users {
		set[u.Email] = struct{}{}
	}
	for _, m := range st.Teams {
		for email := range m {
			set[email] = struct{}{}
		}
	}
	for _, wt := range st.Workspaces {
		for email := range wt.Members {
			set[email] = struct{}{}
		}
	}
	for _, emails := range st.Testers {
		for _, email := range emails {
			set[email] = struct{}{}
		}
	}
	for email := range st.Asking {
		set[email] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for email := range set {
		out = append(out, email)
	}
	slices.Sort(out)
	return out
}

func importDocs(ctx context.Context, e *importer.Env, dir, kind string, emails []string) error {
	entries, err := e.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	byFile := map[string]string{}
	for _, email := range emails {
		byFile[hash(email)+".json"] = email
	}
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		email, ok := byFile[name]
		if !ok {
			e.Warnf("%s/%s belongs to no known account, left out", dir, name)
			continue
		}
		var v map[string]any
		if _, err := e.ReadJSON(dir+"/"+name, &v); err != nil {
			e.Warnf("%s/%s: %v", dir, name, err)
			continue
		}
		if err := e.PutDoc(ctx, kind, email, v); err != nil {
			return fmt.Errorf("%s for %s: %w", kind, email, err)
		}
	}
	return nil
}
