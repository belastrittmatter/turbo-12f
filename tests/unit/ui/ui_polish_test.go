package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
)

func TestAgentListsAllHarnessesModelsAndAvailability(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	body := decode[struct {
		Harnesses    []string                             `json:"harnesses"`
		Models       map[string][]string                  `json:"models"`
		Availability map[string]setup.HarnessAvailability `json:"availability"`
	}](t, a.get("/api/agent", op))

	if strings.Join(body.Harnesses, ",") != "agy,omp" {
		t.Fatalf("harnesses = %v, want agy and omp (there is no Claude connection)", body.Harnesses)
	}
	if body.Models["claude"] != nil {
		t.Fatalf("the picker still offers Claude Code: %+v", body.Models)
	}
	for _, h := range []string{"agy", "omp"} {
		if len(body.Models[h]) == 0 {
			t.Fatalf("models[%q] empty: %+v", h, body.Models)
		}
		if _, ok := body.Availability[h]; !ok {
			t.Fatalf("availability missing %q: %+v", h, body.Availability)
		}
	}
}

func TestNotificationsStatePersistsPerUserAcrossHomeRequests(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "developer")

	if rec := a.post("/api/r/"+bakeryReq+"/bugbash/invite", url.Values{"email": {"lan@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("bugbash invite op = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+bakeryReq+"/bugbash/invite", url.Values{"email": {"ed@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("bugbash invite ed = %d %s", rec.Code, rec.Body.String())
	}

	home1 := decode[struct {
		Notifications []struct {
			ID   string `json:"id"`
			Read bool   `json:"read"`
		} `json:"notifications"`
	}](t, a.get("/api/home", op))
	if len(home1.Notifications) == 0 {
		t.Fatalf("expected at least 1 notification, got %+v", home1)
	}
	notifID := home1.Notifications[0].ID
	if home1.Notifications[0].Read {
		t.Fatalf("notification started read: %+v", home1.Notifications[0])
	}

	if rec := a.post("/api/notifications/state", url.Values{"action": {"read"}, "id": {notifID}}, op); rec.Code != http.StatusOK {
		t.Fatalf("mark read = %d %s", rec.Code, rec.Body.String())
	}
	home2 := decode[struct {
		Notifications []struct {
			ID   string `json:"id"`
			Read bool   `json:"read"`
		} `json:"notifications"`
	}](t, a.get("/api/home", op))
	if !home2.Notifications[0].Read {
		t.Fatalf("expected read=true after mark read, got %+v", home2.Notifications)
	}

	// Editor has separate notification state from Operator.
	edHome := decode[struct {
		Notifications []struct {
			ID   string `json:"id"`
			Read bool   `json:"read"`
		} `json:"notifications"`
	}](t, a.get("/api/home", ed))
	if len(edHome.Notifications) == 0 || edHome.Notifications[0].Read {
		t.Fatalf("expected unread notification for editor, got %+v", edHome.Notifications)
	}

	if rec := a.post("/api/notifications/state", url.Values{"action": {"unread"}, "id": {notifID}}, op); rec.Code != http.StatusOK {
		t.Fatalf("mark unread = %d %s", rec.Code, rec.Body.String())
	}
	home3 := decode[struct {
		Notifications []struct {
			ID   string `json:"id"`
			Read bool   `json:"read"`
		} `json:"notifications"`
	}](t, a.get("/api/home", op))
	if home3.Notifications[0].Read {
		t.Fatalf("expected read=false after mark unread, got %+v", home3.Notifications)
	}

	if rec := a.post("/api/notifications/state", url.Values{"action": {"remove"}, "id": {notifID}}, op); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body.String())
	}
	home4 := decode[struct {
		Notifications []struct {
			ID string `json:"id"`
		} `json:"notifications"`
	}](t, a.get("/api/home", op))
	for _, n := range home4.Notifications {
		if n.ID == notifID {
			t.Fatalf("removed notification %q still returned on /api/home", notifID)
		}
	}
}

func TestArchiveRestoreAndDeleteProjectLifecycle(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "ed@example.com", "bakery-blog", "developer")

	// Create a local project strictly inside Home.Dir so delete cleans its repo clone.
	initRes, err := devops.InitLocalProject(a.home, devops.InitOptions{Slug: "temp-blog", ProjectType: "web-blog"})
	if err != nil {
		t.Fatal(err)
	}
	_ = a.member(op, "ed2@example.com", "temp-blog", "developer")

	// Non-operator cannot archive or delete.
	if rec := a.post("/api/p/bakery-blog/archive", url.Values{"archived": {"1"}}, editor); rec.Code != http.StatusForbidden {
		t.Fatalf("editor archive = %d, want 403", rec.Code)
	}
	if rec := a.post("/api/p/temp-blog/delete", url.Values{"confirmName": {"temp-blog"}}, editor); rec.Code != http.StatusNotFound {
		t.Fatalf("a developer of another project deleting temp-blog = %d, want 404", rec.Code)
	}

	// Archive hides from /api/projects, moves to archivedProjects on /api/home, blocks starting conversations.
	if rec := a.post("/api/p/temp-blog/archive", url.Values{"archived": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("archive = %d %s", rec.Code, rec.Body.String())
	}
	prods := decode[projectsPayload](t, a.get("/api/projects", op))
	for _, p := range prods.Seen {
		if p == "temp-blog" {
			t.Fatalf("archived temp-blog still in /api/projects: %v", prods.Seen)
		}
	}
	home := decode[struct {
		Projects         []string `json:"projects"`
		ArchivedProjects []struct {
			Name string `json:"name"`
		} `json:"archivedProjects"`
	}](t, a.get("/api/home", op))
	if len(home.ArchivedProjects) != 1 || home.ArchivedProjects[0].Name != "temp-blog" {
		t.Fatalf("archivedProjects = %+v", home.ArchivedProjects)
	}
	if rec := a.post("/api/conversations", url.Values{"project": {"temp-blog"}, "text": {"Start while archived"}}, op); rec.Code != http.StatusConflict {
		t.Fatalf("start on archived = %d %s, want 409", rec.Code, rec.Body.String())
	}

	// Restore brings it back.
	if rec := a.post("/api/p/temp-blog/archive", url.Values{"archived": {"0"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	prodsAfter := decode[projectsPayload](t, a.get("/api/projects", op))
	var found bool
	for _, p := range prodsAfter.Seen {
		if p == "temp-blog" {
			found = true
		}
	}
	if !found {
		t.Fatalf("restored temp-blog missing from /api/projects: %v", prodsAfter.Seen)
	}

	// Wrong confirmation name rejected.
	if rec := a.post("/api/p/temp-blog/delete", url.Values{"confirmName": {"wrong"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong confirmName = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Delete removes project entry, team, and local clone inside Home.Dir.
	if rec := a.post("/api/p/temp-blog/delete", url.Values{"confirmName": {"temp-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(initRes.RepoDir); !os.IsNotExist(err) {
		t.Fatalf("repo dir %s still exists after delete: err=%v", initRes.RepoDir, err)
	}
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := st.Teams["temp-blog"]; exists {
		t.Fatalf("team for deleted project still exists in access.json")
	}
	connected, err := a.home.ConnectedProjects()
	if err != nil {
		t.Fatal(err)
	}
	for _, cp := range connected {
		if cp.Name == "temp-blog" {
			t.Fatalf("deleted temp-blog still registered in projects.json: %+v", cp)
		}
	}
}

func TestAccessKnownContactsProjectInviteTailscaleAndSelfUnlink(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	_ = a.member(op, "ed@example.com", "bakery-blog", "developer")

	// Operator invites with Tailscale handle from /api/p/{project}/access/invite.
	if rec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email":     {"mate@example.com"},
		"level":     {"pm"},
		"tailscale": {"mate@github"},
	}, op); rec.Code != http.StatusOK {
		t.Fatalf("project invite with tailscale = %d %s", rec.Code, rec.Body.String())
	}

	accessResp := decode[struct {
		KnownContacts []struct {
			Email     string `json:"email"`
			Tailscale string `json:"tailscale"`
		} `json:"knownContacts"`
	}](t, a.get("/api/access", op))
	var sawMate bool
	for _, c := range accessResp.KnownContacts {
		if c.Email == "mate@example.com" && c.Tailscale == "mate@github" {
			sawMate = true
		}
	}
	if !sawMate {
		t.Fatalf("expected mate@example.com with tailscale in knownContacts: %+v", accessResp.KnownContacts)
	}

	// Link and unlink own Tailscale on operator.
	if err := a.acc.SetTailscale(access.User{Email: "lan@example.com", Operator: true}, "lan@example.com", "lan@github"); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/account/tailscale", url.Values{"unlink": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("unlink own tailscale = %d %s", rec.Code, rec.Body.String())
	}
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range st.Users {
		if u.Email == "lan@example.com" && u.Tailscale != "" {
			t.Fatalf("expected tailscale cleared after unlink, got %q", u.Tailscale)
		}
	}
}
