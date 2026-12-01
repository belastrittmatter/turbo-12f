package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Every mutation reads one consistent snapshot of the identity tables, lets the caller change it in memory, and
// writes only the rows that differ in one transaction. The transaction starts by moving access_head from the
// revision the snapshot carried to the next one; a writer holding a stale snapshot trips the table's CHECK, the
// transaction rolls back and the mutation runs again on fresh data. Row constraints (primary keys, the unique
// tailscale and handle indexes, foreign keys) stay as the second line of defence.

const (
	logStream      = "access"
	maxWriteTries  = 16
	revCheckName   = "access_head_rev_check"
	checkViolation = "23514"

	docProfile       = "user-profile"
	docNotifications = "notifications"
	docPublicProfile = "public-profile"
)

func bg() context.Context { return context.Background() }

// snapshotSQL is one statement, so every table is read at the same instant. %[1]s and %[2]s are the expressions
// for sessions and tokens, which only writers need.
const snapshotSQL = `SELECT
 (SELECT rev FROM access_head),
 (SELECT coalesce(json_agg(json_build_object('email', email, 'operator', operator,
    'created', extract(epoch FROM created_at)::float8, 'password_hash', password_hash, 'tailscale', tailscale,
    'needs_onboarding', needs_onboarding, 'handle', handle, 'avatar', avatar, 'github_id', github_id, 'github_login', github_login,
    'github_linked', extract(epoch FROM github_linked_at)::float8) ORDER BY created_at, email), '[]'::json) FROM users),
 (SELECT coalesce(json_agg(json_build_object('team', team, 'email', email, 'level', level)), '[]'::json) FROM team_members),
 (SELECT coalesce(json_agg(json_build_object('slug', name, 'doc', doc)), '[]'::json) FROM workspaces),
 (SELECT coalesce(json_agg(json_build_object('slug', slug, 'email', email, 'role', role, 'by', invited_by,
    'invited', extract(epoch FROM invited_at)::float8)), '[]'::json) FROM workspace_members),
 (SELECT coalesce(json_agg(json_build_object('project', project, 'slug', slug)), '[]'::json) FROM workspace_projects),
 (SELECT coalesce(json_agg(json_build_object('request', request_id, 'email', email)), '[]'::json) FROM testers),
 (SELECT coalesce(json_agg(json_build_object('slug', slug, 'email', email, 'code', code,
    'created', extract(epoch FROM created_at)::float8, 'expires', extract(epoch FROM expires_at)::float8)), '[]'::json)
    FROM team_access_requests WHERE expires_at >= to_timestamp($1::float8)),
 %s,
 %s`

const (
	sessionsFull = `(SELECT coalesce(json_agg(json_build_object('id', id, 'email', email,
    'expires', extract(epoch FROM expires_at)::float8)), '[]'::json) FROM sessions WHERE expires_at >= to_timestamp($1::float8))`
	tokensFull = `(SELECT coalesce(json_agg(json_build_object('token', token, 'email', email, 'purpose', purpose, 'payload', payload,
    'expires', extract(epoch FROM expires_at)::float8)), '[]'::json) FROM auth_tokens WHERE expires_at >= to_timestamp($1::float8))`
	none = `'[]'::json`
)

type (
	memberRow struct {
		Team  string `json:"team"`
		Email string `json:"email"`
		Level string `json:"level"`
	}
	wsDoc struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Icon        string  `json:"icon,omitempty"`
		Created     float64 `json:"created"`
		CreatedBy   string  `json:"created_by"`
	}
	wsRow struct {
		Slug string `json:"slug"`
		Doc  wsDoc  `json:"doc"`
	}
	wsMemberRow struct {
		Slug    string   `json:"slug"`
		Email   string   `json:"email"`
		Role    string   `json:"role"`
		By      string   `json:"by"`
		Invited *float64 `json:"invited"`
	}
	wsProjectRow struct {
		Project string `json:"project"`
		Slug    string `json:"slug"`
	}
	testerRow struct {
		Request string `json:"request"`
		Email   string `json:"email"`
	}
	tokenRow struct {
		Token string `json:"token"`
		token
	}
	sessionRow struct {
		ID string `json:"id"`
		session
	}
)

// Read returns the accounts, project teams, workspaces, testers and waiting sign-ups. Sessions and one-time
// tokens are not part of it.
//
// A Store from Open serves it from the process's last read while the access_head revision is unchanged (see
// cache.go); the State is the caller's own copy.
func (s Store) Read() (State, error) {
	if s.cache == nil {
		st, _, err := s.load(bg(), false)
		return st, err
	}
	st, gen, ok, err := s.cachedSnapshot()
	if err != nil || ok {
		return st, err
	}
	st, rev, err := s.load(bg(), false)
	if err != nil {
		return State{}, err
	}
	s.cache.storeSnapshot(st, rev, gen)
	return st, nil
}

func (s Store) load(ctx context.Context, withSecrets bool) (State, int64, error) {
	sessions, tokens := none, none
	if withSecrets {
		sessions, tokens = sessionsFull, tokensFull
	}
	res, err := s.DB.Query(ctx, fmt.Sprintf(snapshotSQL, sessions, tokens), unix(s.now()))
	if err != nil {
		return State{}, 0, err
	}
	if res.Len() != 1 {
		return State{}, 0, errors.New("access: the access_head row is missing; run the database migrations")
	}
	var (
		rev      int64
		users    []User
		members  []memberRow
		wss      []wsRow
		wsm      []wsMemberRow
		wsp      []wsProjectRow
		testers  []testerRow
		requests []TeamRequest
		sessRows []sessionRow
		tokRows  []tokenRow
	)
	if err := res.Row(0).Scan(&rev, &users, &members, &wss, &wsm, &wsp, &testers, &requests, &sessRows, &tokRows); err != nil {
		return State{}, 0, err
	}
	st := State{
		Users:      users,
		Teams:      map[string]map[string]string{},
		Workspaces: map[string]WorkspaceTeam{},
		Tokens:     map[string]token{},
		Sessions:   map[string]session{},
		Requests:   map[string]map[string]TeamRequest{},
	}
	for _, m := range members {
		if st.Teams[m.Team] == nil {
			st.Teams[m.Team] = map[string]string{}
		}
		st.Teams[m.Team][m.Email] = m.Level
	}
	for _, w := range wss {
		st.Workspaces[w.Slug] = WorkspaceTeam{
			Slug: w.Slug, Name: w.Doc.Name, Description: w.Doc.Description, Icon: w.Doc.Icon, Created: w.Doc.Created, CreatedBy: w.Doc.CreatedBy,
			Members: map[string]string{}, Projects: []string{},
		}
	}
	for _, m := range wsm {
		wt, ok := st.Workspaces[m.Slug]
		if !ok {
			continue
		}
		wt.Members[m.Email] = m.Role
		if m.Invited != nil {
			if wt.Invites == nil {
				wt.Invites = map[string]TeamInvite{}
			}
			wt.Invites[m.Email] = TeamInvite{By: m.By, Created: *m.Invited}
			st.Workspaces[m.Slug] = wt
		}
	}
	for _, p := range wsp {
		if wt, ok := st.Workspaces[p.Slug]; ok {
			wt.Projects = append(wt.Projects, p.Project)
			st.Workspaces[p.Slug] = wt
		}
	}
	for slug, wt := range st.Workspaces {
		slices.Sort(wt.Projects)
		st.Workspaces[slug] = wt
	}
	for _, t := range testers {
		st.addTester(t.Request, t.Email)
	}
	for _, r := range requests {
		if st.Requests[r.Slug] == nil {
			st.Requests[r.Slug] = map[string]TeamRequest{}
		}
		st.Requests[r.Slug][r.Email] = r
	}
	for _, t := range tokRows {
		st.Tokens[t.Token] = t.token
	}
	for _, x := range sessRows {
		st.Sessions[x.ID] = x.session
	}
	return st, rev, nil
}

func (st *State) addTester(req, email string) {
	if st.Testers == nil {
		st.Testers = map[string][]string{}
	}
	if !slices.Contains(st.Testers[req], email) {
		st.Testers[req] = append(st.Testers[req], email)
	}
}

// clone copies every map and slice so a mutation can be diffed against the snapshot it started from.
func (st State) clone() State {
	out := State{
		Users:      slices.Clone(st.Users),
		Teams:      make(map[string]map[string]string, len(st.Teams)),
		Workspaces: make(map[string]WorkspaceTeam, len(st.Workspaces)),
		Tokens:     make(map[string]token, len(st.Tokens)),
		Sessions:   make(map[string]session, len(st.Sessions)),
		Requests:   make(map[string]map[string]TeamRequest, len(st.Requests)),
	}
	for k, v := range st.Teams {
		out.Teams[k] = maps.Clone(v)
	}
	for k, wt := range st.Workspaces {
		wt.Members = maps.Clone(wt.Members)
		wt.Projects = slices.Clone(wt.Projects)
		wt.Invites = maps.Clone(wt.Invites)
		out.Workspaces[k] = wt
	}
	maps.Copy(out.Tokens, st.Tokens)
	maps.Copy(out.Sessions, st.Sessions)
	for k, v := range st.Requests {
		out.Requests[k] = maps.Clone(v)
	}
	if st.Testers != nil {
		out.Testers = make(map[string][]string, len(st.Testers))
		for k, v := range st.Testers {
			out.Testers[k] = slices.Clone(v)
		}
	}
	return out
}

// rows is a State flattened to the row sets of its tables, each keyed by primary key.
type (
	pair      struct{ a, b string }
	memberVal struct {
		role, by string
		pending  bool
		created  float64
	}
	rows struct {
		users      map[string]User
		teamLevel  map[pair]string
		workspaces map[string]wsDoc
		wsMembers  map[pair]memberVal
		wsProjects map[string]string
		testers    map[pair]struct{}
		requests   map[pair]TeamRequest
		tokens     map[string]token
		sessions   map[string]session
	}
)

func (st State) rows() rows {
	r := rows{
		users:      make(map[string]User, len(st.Users)),
		teamLevel:  map[pair]string{},
		workspaces: map[string]wsDoc{},
		wsMembers:  map[pair]memberVal{},
		wsProjects: map[string]string{},
		testers:    map[pair]struct{}{},
		requests:   map[pair]TeamRequest{},
		tokens:     st.Tokens,
		sessions:   st.Sessions,
	}
	for _, u := range st.Users {
		r.users[u.Email] = u
	}
	for project, members := range st.Teams {
		for email, level := range members {
			r.teamLevel[pair{project, email}] = level
		}
	}
	slugs := make([]string, 0, len(st.Workspaces))
	for slug := range st.Workspaces {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	for _, slug := range slugs {
		wt := st.Workspaces[slug]
		r.workspaces[slug] = wsDoc{Name: wt.Name, Description: wt.Description, Icon: wt.Icon, Created: wt.Created, CreatedBy: wt.CreatedBy}
		for email, role := range wt.Members {
			v := memberVal{role: role}
			if inv, ok := wt.Invites[email]; ok {
				v.pending, v.by, v.created = true, inv.By, inv.Created
			}
			r.wsMembers[pair{slug, email}] = v
		}
		for _, p := range wt.Projects {
			if _, taken := r.wsProjects[p]; !taken {
				r.wsProjects[p] = slug
			}
		}
	}
	for req, emails := range st.Testers {
		for _, e := range emails {
			r.testers[pair{req, e}] = struct{}{}
		}
	}
	for slug, byEmail := range st.Requests {
		for email, req := range byEmail {
			r.requests[pair{slug, email}] = req
		}
	}
	return r
}

func diffRows[K comparable, V comparable](old, cur map[K]V, del func(K) db.Stmt, put func(K, V) db.Stmt) (dels, puts []db.Stmt) {
	for k := range old {
		if _, ok := cur[k]; !ok {
			dels = append(dels, del(k))
		}
	}
	for k, v := range cur {
		if o, ok := old[k]; !ok || o != v {
			puts = append(puts, put(k, v))
		}
	}
	return dels, puts
}

func putUser(u User) db.Stmt {
	var githubID, githubLinked any
	if u.GitHubID != 0 {
		githubID = u.GitHubID
		githubLinked = u.GitHubLinked
	}
	return db.Idem(`INSERT INTO users (email, operator, password_hash, tailscale, needs_onboarding, handle, created_at,
  github_id, github_login, github_linked_at, avatar)
VALUES ($1::text, $2::boolean, $3::text, $4::text, $5::boolean, $6::text, to_timestamp($7::float8),
  $8::bigint, $9::text, to_timestamp($10::float8), $11::text)
ON CONFLICT (email) DO UPDATE SET operator = EXCLUDED.operator, password_hash = EXCLUDED.password_hash,
  tailscale = EXCLUDED.tailscale, needs_onboarding = EXCLUDED.needs_onboarding, handle = EXCLUDED.handle,
  github_id = EXCLUDED.github_id, github_login = EXCLUDED.github_login, github_linked_at = EXCLUDED.github_linked_at,
  avatar = EXCLUDED.avatar`,
		u.Email, u.Operator, u.PasswordHash, u.Tailscale, u.NeedsOnboarding, u.Handle, u.Created,
		githubID, u.GitHubLogin, githubLinked, u.Avatar)
}

func putWorkspace(slug string, d wsDoc) db.Stmt {
	return db.Idem(`INSERT INTO workspaces (name, doc) VALUES ($1::text, $2::jsonb)
ON CONFLICT (name) DO UPDATE SET doc = EXCLUDED.doc`, slug, d)
}

func putWsMember(k pair, v memberVal) db.Stmt {
	var invitedAt any
	if v.pending {
		invitedAt = v.created
	}
	return db.Idem(`INSERT INTO workspace_members (slug, email, role, invited_by, invited_at)
VALUES ($1::text, $2::text, $3::text, $4::text, to_timestamp($5::float8))
ON CONFLICT (slug, email) DO UPDATE SET role = EXCLUDED.role, invited_by = EXCLUDED.invited_by, invited_at = EXCLUDED.invited_at`,
		k.a, k.b, v.role, v.by, invitedAt)
}

func putRequest(k pair, r TeamRequest) db.Stmt {
	return db.Idem(`INSERT INTO team_access_requests (slug, email, code, created_at, expires_at)
VALUES ($1::text, $2::text, $3::text, to_timestamp($4::float8), to_timestamp($5::float8))
ON CONFLICT (slug, email) DO UPDATE SET code = EXCLUDED.code, created_at = EXCLUDED.created_at, expires_at = EXCLUDED.expires_at`,
		k.a, k.b, r.Code, r.Created, r.Expires)
}

func putToken(key string, t token) db.Stmt {
	return db.Idem(`INSERT INTO auth_tokens (token, email, purpose, payload, expires_at)
VALUES ($1::text, $2::text, $3::text, $4::text, to_timestamp($5::float8))
ON CONFLICT (token) DO UPDATE SET email = EXCLUDED.email, purpose = EXCLUDED.purpose, payload = EXCLUDED.payload,
  expires_at = EXCLUDED.expires_at`,
		key, t.Email, t.Purpose, t.Payload, t.Expires)
}

func putSession(id string, ss session) db.Stmt {
	return db.Idem(`INSERT INTO sessions (id, email, expires_at) VALUES ($1::text, $2::text, to_timestamp($3::float8))
ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, expires_at = EXCLUDED.expires_at`, id, ss.Email, ss.Expires)
}

func putTeamLevel(k pair, level string) db.Stmt {
	return db.Idem(`INSERT INTO team_members (team, email, level) VALUES ($1::text, $2::text, $3::text)
ON CONFLICT (team, email) DO UPDATE SET level = EXCLUDED.level`, k.a, k.b, level)
}

func putTester(k pair, _ struct{}) db.Stmt {
	return db.Idem(`INSERT INTO testers (request_id, email) VALUES ($1::text, $2::text) ON CONFLICT DO NOTHING`, k.a, k.b)
}

func putWsProject(project, slug string) db.Stmt {
	return db.Idem(`INSERT INTO workspace_projects (project, slug) VALUES ($1::text, $2::text)
ON CONFLICT (project) DO UPDATE SET slug = EXCLUDED.slug`, project, slug)
}

// writeStmts is the transaction that turns the snapshot before into cur: deletes children first, then upserts
// parents first. It returns nil when nothing changed.
func (s Store) writeStmts(before, cur State, logged []map[string]any, rev int64) ([]db.Stmt, error) {
	old, now := before.rows(), cur.rows()
	var dels []db.Stmt
	var groups [][]db.Stmt
	add := func(d, p []db.Stmt) { dels, groups = append(dels, d...), append(groups, p) }

	add(diffRows(old.requests, now.requests,
		func(k pair) db.Stmt {
			return db.Idem(`DELETE FROM team_access_requests WHERE slug = $1 AND email = $2`, k.a, k.b)
		}, putRequest))
	add(diffRows(old.tokens, now.tokens,
		func(k string) db.Stmt { return db.Idem(`DELETE FROM auth_tokens WHERE token = $1`, k) }, putToken))
	add(diffRows(old.sessions, now.sessions,
		func(k string) db.Stmt { return db.Idem(`DELETE FROM sessions WHERE id = $1`, k) }, putSession))
	add(diffRows(old.testers, now.testers,
		func(k pair) db.Stmt {
			return db.Idem(`DELETE FROM testers WHERE request_id = $1 AND email = $2`, k.a, k.b)
		}, putTester))
	add(diffRows(old.teamLevel, now.teamLevel,
		func(k pair) db.Stmt {
			return db.Idem(`DELETE FROM team_members WHERE team = $1 AND email = $2`, k.a, k.b)
		}, putTeamLevel))
	add(diffRows(old.wsProjects, now.wsProjects,
		func(k string) db.Stmt { return db.Idem(`DELETE FROM workspace_projects WHERE project = $1`, k) }, putWsProject))
	add(diffRows(old.wsMembers, now.wsMembers,
		func(k pair) db.Stmt {
			return db.Idem(`DELETE FROM workspace_members WHERE slug = $1 AND email = $2`, k.a, k.b)
		}, putWsMember))
	add(diffRows(old.workspaces, now.workspaces,
		func(k string) db.Stmt { return db.Idem(`DELETE FROM workspaces WHERE name = $1`, k) }, putWorkspace))
	add(diffRows(old.users, now.users,
		func(k string) db.Stmt {
			return db.Idem(`WITH gone AS (DELETE FROM documents WHERE kind IN ($2, $3, $4) AND key = $1)
DELETE FROM users WHERE email = $1`, k, docProfile, docNotifications, docPublicProfile)
		}, func(_ string, u User) db.Stmt { return putUser(u) }))
	puts := 0
	for _, g := range groups {
		puts += len(g)
	}
	if len(dels)+puts == 0 && len(logged) == 0 {
		return nil, nil
	}
	nowF := unix(s.now())
	stmts := []db.Stmt{db.S(`UPDATE access_head SET rev = CASE WHEN rev = $1::bigint THEN $1::bigint + 1 ELSE -1 END`, rev)}
	stmts = append(stmts,
		db.Idem(`DELETE FROM sessions WHERE expires_at < to_timestamp($1::float8)`, nowF),
		db.Idem(`DELETE FROM auth_tokens WHERE expires_at < to_timestamp($1::float8)`, nowF),
		db.Idem(`DELETE FROM team_access_requests WHERE expires_at < to_timestamp($1::float8)`, nowF))
	stmts = append(stmts, dels...)
	// Groups were added children first (the order deletes need); upserts need the parents first.
	for _, g := range slices.Backward(groups) {
		stmts = append(stmts, g...)
	}
	for _, entry := range logged {
		entry["at"] = nowF
		line, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, db.S(`INSERT INTO log_entries (stream, at, line) VALUES ($1, to_timestamp($2::float8), $3::jsonb)`,
			logStream, nowF, json.RawMessage(line)))
	}
	return stmts, nil
}

func isStale(err error) bool {
	var e *db.Error
	return errors.As(err, &e) && e.Code == checkViolation && (e.Constraint == revCheckName || strings.Contains(e.Message, revCheckName))
}

func retryPause(ctx context.Context, attempt int) error {
	t := time.NewTimer(time.Duration(5+rand.Int64N(20)<<min(attempt, 5)) * time.Millisecond)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// update runs fn on a snapshot and writes what it changed. fn may run more than once when another writer got in
// between, so it must derive everything from its argument. The returned entries go to the access log in the same
// transaction.
func (s Store) update(fn func(*State) ([]map[string]any, error)) error {
	ctx := bg()
	for attempt := 0; ; attempt++ {
		st, rev, err := s.load(ctx, true)
		if err != nil {
			return err
		}
		before := st.clone()
		logged, err := fn(&st)
		if err != nil {
			return err
		}
		stmts, err := s.writeStmts(before, st, logged, rev)
		if err != nil || stmts == nil {
			return err
		}
		_, err = s.DB.Batch(ctx, stmts...)
		s.cache.invalidate()
		if err == nil || !isStale(err) {
			return mapWriteErr(err)
		}
		if attempt+1 >= maxWriteTries {
			return fmt.Errorf("access: the identity tables kept changing under this update (%d attempts)", attempt+1)
		}
		if err := retryPause(ctx, attempt); err != nil {
			return err
		}
	}
}

// mapWriteErr turns a constraint backstop into the package's own input errors.
func mapWriteErr(err error) error {
	switch {
	case err == nil:
		return nil
	case db.IsUnique(err, "users_handle_idx"):
		return inputError("that handle is already taken")
	case db.IsUnique(err, "users_tailscale_idx"):
		return fmt.Errorf("that Tailscale login is %w", ErrTailscaleClaimed)
	case db.IsUnique(err, "users_github_id_idx"):
		return ErrGitHubClaimed
	}
	return err
}

const userCols = `u.email, u.operator, extract(epoch FROM u.created_at)::float8, u.password_hash, u.tailscale, u.needs_onboarding, u.handle,
  coalesce(u.github_id, 0), u.github_login, coalesce(extract(epoch FROM u.github_linked_at)::float8, 0), u.avatar`

func scanUser(r db.Row) (User, error) {
	var u User
	return u, r.Scan(&u.Email, &u.Operator, &u.Created, &u.PasswordHash, &u.Tailscale, &u.NeedsOnboarding, &u.Handle,
		&u.GitHubID, &u.GitHubLogin, &u.GitHubLinked, &u.Avatar)
}

func (s Store) oneUser(query string, args ...any) (User, bool, error) {
	res, err := s.DB.Query(bg(), query, args...)
	if err != nil || res.Len() == 0 {
		return User{}, false, err
	}
	u, err := scanUser(res.Row(0))
	return u, err == nil, err
}

func (s Store) userByEmail(email string) (User, bool, error) {
	return s.oneUser(`SELECT `+userCols+` FROM users u WHERE u.email = $1`, email)
}

// userByTailscaleLogin finds the account that claimed login, or the one whose address is login.
func (s Store) userByTailscaleLogin(login string) (User, bool, error) {
	return s.oneUser(`SELECT `+userCols+` FROM users u WHERE (u.tailscale <> '' AND u.tailscale = $1) OR u.email = $1
ORDER BY (u.tailscale = $1) DESC LIMIT 1`, login)
}

// User returns the account that holds a live session.
// A Store from Open remembers the account of a session for a short while (see cache.go); a sign-out on this
// process, or any change to the identity tables, ends that at once.
func (s Store) User(sessionID string) (User, bool, error) {
	if sessionID == "" {
		return User{}, false, nil
	}
	key := hash(sessionID)
	var gen uint64
	if s.cache != nil {
		u, g, ok, err := s.cachedUserFor(key)
		if err != nil || ok {
			return u, ok, err
		}
		gen = g
	}
	res, err := s.DB.Query(bg(), `SELECT `+userCols+`, (SELECT rev FROM access_head), extract(epoch FROM x.expires_at)::float8
FROM sessions x JOIN users u ON u.email = x.email
WHERE x.id = $1 AND x.expires_at >= to_timestamp($2::float8)`, key, unix(s.now()))
	if err != nil || res.Len() == 0 {
		return User{}, false, err
	}
	var (
		u       User
		rev     int64
		expires float64
	)
	row := res.Row(0)
	if err := row.Scan(&u.Email, &u.Operator, &u.Created, &u.PasswordHash, &u.Tailscale, &u.NeedsOnboarding, &u.Handle,
		&u.GitHubID, &u.GitHubLogin, &u.GitHubLinked, &u.Avatar, &rev, &expires); err != nil {
		return User{}, false, err
	}
	if s.cache != nil {
		s.cache.storeUser(key, u, rev, expires, gen)
	}
	return u, true, nil
}

// OtherSessions counts the live sessions of the account other than keepSessionID.
func (s Store) OtherSessions(email, keepSessionID string) (int, error) {
	keep := ""
	if keepSessionID != "" {
		keep = hash(keepSessionID)
	}
	res, err := s.DB.Query(bg(), `SELECT count(*) FROM sessions WHERE email = $1 AND expires_at >= to_timestamp($2::float8) AND id <> $3`,
		Normalize(email), unix(s.now()), keep)
	if err != nil {
		return 0, err
	}
	var n int
	return n, res.Row(0).Scan(&n)
}

// SignOut ends one session. Deleting a row cannot conflict with a snapshot writer, which only touches the rows it
// changed.
func (s Store) SignOut(sessionID string) error {
	if sessionID == "" {
		return nil
	}
	key := hash(sessionID)
	_, err := s.DB.ExecIdem(bg(), `DELETE FROM sessions WHERE id = $1`, key)
	s.cache.forgetUser(key)
	return err
}

// LogEntry is one line of the access log.
type LogEntry = map[string]any

// ReadLog returns the access log, oldest first.
func (s Store) ReadLog() ([]LogEntry, error) {
	entries, err := s.DB.ReadLog(bg(), logStream, 0, 0)
	if err != nil {
		return nil, err
	}
	out := make([]LogEntry, 0, len(entries))
	for _, e := range entries {
		var m LogEntry
		if err := json.Unmarshal(e.Line, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}
