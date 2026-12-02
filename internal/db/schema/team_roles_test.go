package schema_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
)

func TestTeamRolesMigrationMapsTheOldRolesAndLevels(t *testing.T) {
	c := dbtest.Scratch(t)
	all, err := schema.All()
	if err != nil {
		t.Fatal(err)
	}
	run := func(sql string) {
		t.Helper()
		if _, err := c.Exec(ctx(t), "DO $x$\nBEGIN\n"+sql+"\nEND\n$x$"); err != nil {
			t.Fatalf("%.60s: %v", sql, err)
		}
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := c.Exec(ctx(t), sql); err != nil {
			t.Fatalf("%.60s: %v", sql, err)
		}
	}
	var roles schema.Migration
	for _, m := range all {
		if m.Name == "team_roles" {
			roles = m
			break
		}
		run(m.SQL)
	}
	if roles.Version == 0 {
		t.Fatal("no team_roles migration")
	}
	for _, email := range []string{"a@x.y", "b@x.y", "c@x.y", "d@x.y"} {
		exec(`INSERT INTO users (email) VALUES ('` + email + `')`)
	}
	exec(`INSERT INTO workspaces (name, doc) VALUES
		('core', '{"name":"Core","created":1,"members":{"a@x.y":"owner","b@x.y":"member","c@x.y":"viewer","d@x.y":"client"}}'),
		('plain', '{"name":"Plain","created":2}')`)
	exec(`INSERT INTO workspace_members (slug, email, role) VALUES
		('core', 'a@x.y', 'owner'), ('core', 'b@x.y', 'member'), ('core', 'c@x.y', 'viewer'), ('core', 'd@x.y', 'client'),
		('plain', 'a@x.y', 'owner')`)
	exec(`INSERT INTO team_members (team, email, level) VALUES ('shop', 'a@x.y', 'editor'), ('shop', 'b@x.y', 'viewer')`)

	run(roles.SQL)

	text := func(sql string) map[string]string {
		t.Helper()
		res, err := c.Query(ctx(t), sql)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		rows, err := db.Collect(res, func(r db.Row) ([2]string, error) {
			var kv [2]string
			return kv, r.Scan(&kv[0], &kv[1])
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, kv := range rows {
			out[kv[0]] = kv[1]
		}
		return out
	}
	want := func(got, want map[string]string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	want(text(`SELECT slug || '/' || email, role FROM workspace_members`), map[string]string{
		"core/a@x.y": "admin", "core/b@x.y": "developer", "core/c@x.y": "pm", "core/d@x.y": "client", "plain/a@x.y": "admin",
	})
	want(text(`SELECT team || '/' || email, level FROM team_members`), map[string]string{
		"shop/a@x.y": "developer", "shop/b@x.y": "pm",
	})
	want(text(`SELECT 'core/' || e.key, e.value #>> '{}' FROM workspaces w, jsonb_each(w.doc -> 'members') e WHERE w.name = 'core'`), map[string]string{
		"core/a@x.y": "admin", "core/b@x.y": "developer", "core/c@x.y": "pm", "core/d@x.y": "client",
	})

	for _, role := range []string{"ba", "pm", "developer", "admin", "client"} {
		exec(`INSERT INTO workspace_members (slug, email, role) VALUES ('plain', 'd@x.y', '` + role + `') ON CONFLICT (slug, email) DO UPDATE SET role = EXCLUDED.role`)
	}
	for _, old := range []string{"owner", "member", "viewer"} {
		if _, err := c.Exec(ctx(t), `UPDATE workspace_members SET role = '`+old+`' WHERE slug = 'plain' AND email = 'd@x.y'`); err == nil {
			t.Errorf("the old team role %s is still accepted", old)
		}
	}
	for _, old := range []string{"editor", "viewer"} {
		if _, err := c.Exec(ctx(t), `UPDATE team_members SET level = '`+old+`' WHERE team = 'shop' AND email = 'a@x.y'`); err == nil {
			t.Errorf("the old project level %s is still accepted", old)
		}
	}
}
