package access

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportOldAccessHome(t *testing.T) {
	c := dbtest.New(t)
	home := filepath.Join(t.TempDir(), "home")
	const far = 4102444800 // 2100-01-01
	writeFile(t, filepath.Join(home, "access", "access.json"), fmt.Sprintf(`{
 "users": [
  {"email":"op@example.com","operator":true,"created":1700000000.5,"password_hash":"pbkdf2-sha256$x","handle":"op"},
  {"email":"dev@example.com","created":1700000100,"tailscale":"dev@github","needs_onboarding":true}
 ],
 "teams": {"bakery": {"dev@example.com": "editor"}},
 "workspaces": {"core": {"slug":"core","name":"Core","description":"d","created":1700000200,"created_by":"op@example.com",
   "members":{"op@example.com":"owner","dev@example.com":"member"},"projects":["bakery"],
   "invites":{"dev@example.com":{"by":"op@example.com","created":1700000300}}}},
 "tokens": {%q: {"email":"dev@example.com","purpose":"invite","expires":%d}},
 "sessions": {%q: {"email":"op@example.com","expires":%d}, %q: {"email":"gone@example.com","expires":%d}},
 "testers": {"r-1": ["dev@example.com"]},
 "asking": {"new@example.com": {"session":"abc","created":1700000400,"expires":%d}}
}`, hash("invite-link"), far, hash("op-session"), far, hash("ghost-session"), far, far))
	writeFile(t, filepath.Join(home, "access", "log.jsonl"), `{"by":"shell","action":"bootstrap-link","at":1700000000}`+"\n")
	writeFile(t, filepath.Join(home, "access", "profiles", hash("op@example.com")+".json"), `{"displayName":"Op"}`)
	writeFile(t, filepath.Join(home, "access", "notifications", hash("dev@example.com")+".json"), `{"read":{"n1":5}}`)
	writeFile(t, filepath.Join(home, "access", "profiles", hash("nobody@example.com")+".json"), `{"displayName":"Nobody"}`)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for pass := range 2 {
		rep, err := importer.Run(ctx, c, home, importer.Options{Only: []string{"identity"}})
		if err != nil || rep.Failed() {
			t.Fatalf("pass %d: err=%v report=%+v", pass, err, rep.Steps)
		}
	}

	s := Open(c)
	st := mustRead(t, s)
	if len(st.Users) != 2 || !st.IsOperator("op@example.com") || st.Users[1].Tailscale != "dev@github" || !st.Users[1].NeedsOnboarding {
		t.Fatalf("users = %+v", st.Users)
	}
	if st.Users[0].Handle != "op" || st.Users[0].Created != 1700000000.5 {
		t.Fatalf("op = %+v", st.Users[0])
	}
	if st.Teams["bakery"]["dev@example.com"] != Editor {
		t.Fatalf("project team = %v", st.Teams)
	}
	wt := st.Workspaces["core"]
	if wt.Name != "Core" || wt.Members["dev@example.com"] != TeamMember || wt.Members["op@example.com"] != TeamOwner ||
		len(wt.Projects) != 1 || wt.Invites["dev@example.com"].By != "op@example.com" || wt.Invites["dev@example.com"].Created != 1700000300 {
		t.Fatalf("workspace = %+v", wt)
	}
	if got := st.Testers["r-1"]; len(got) != 1 || got[0] != "dev@example.com" {
		t.Fatalf("testers = %v", st.Testers)
	}
	if a, ok := st.Asking["new@example.com"]; !ok || a.Session != "abc" || a.Created != 1700000400 {
		t.Fatalf("asking = %v", st.Asking)
	}
	if u, ok, err := s.User("op-session"); err != nil || !ok || u.Email != "op@example.com" {
		t.Fatalf("imported session: %+v ok=%v err=%v", u, ok, err)
	}
	if _, ok, _ := s.User("ghost-session"); ok {
		t.Fatal("a session of a missing account was imported")
	}
	if _, _, err := s.Redeem("invite-link", "", ""); err != nil {
		t.Fatalf("imported invite link: %v", err)
	}
	if p, ok, err := s.ReadProfile("op@example.com"); err != nil || !ok || p.DisplayName != "Op" {
		t.Fatalf("profile = %+v ok=%v err=%v", p, ok, err)
	}
	if _, ok, _ := s.ReadProfile("nobody@example.com"); ok {
		t.Fatal("a profile of an unknown account was imported")
	}
	if n, err := s.ReadNotifications("dev@example.com"); err != nil || n.Read["n1"] != 5 {
		t.Fatalf("notifications = %+v err=%v", n, err)
	}
	if entries, err := s.ReadLog(); err != nil || len(entries) < 1 || entries[0]["action"] != "bootstrap-link" {
		t.Fatalf("log = %v err=%v", entries, err)
	}
}
