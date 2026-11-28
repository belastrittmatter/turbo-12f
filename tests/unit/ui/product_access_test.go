package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func seedBakeryConversations(t *testing.T, a *app, openerEmail string) (firstID, secondID string) {
	t.Helper()
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)
	firstID = "r-20261125-110000-aa11"
	secondID = "r-20261125-110001-aa22"
	for id, text := range map[string]string{
		firstID:  "Existing bakery conversation",
		secondID: "Second bakery conversation",
	} {
		if err := rolecontext.Open(a.home, id, text, rolecontext.Options{
			Person:     openerEmail,
			ProductDir: repo,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.home.Append(id, record.Event{
			Type:   record.EvProductBound,
			Detail: map[string]any{"repo": repo},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.home.Append(id, record.Event{
			Type:   record.EvQuestion,
			Detail: map[string]any{"question": "How many posts per page?"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	return firstID, secondID
}

func TestProductAccessEndpointsInviteUpdateRemoveAndSync(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "ed@example.com", "bakery-blog", "editor")
	viewer := a.member(op, "view@example.com", "bakery-blog", "viewer")
	outsider := a.member(op, "out@example.com", "florist", "editor")

	type productAccessResp struct {
		Product    string   `json:"product"`
		CanManage  bool     `json:"canManage"`
		Mail       bool     `json:"mail"`
		Operators  []string `json:"operators"`
		KnownUsers []string `json:"knownUsers"`
		Members    []struct {
			Email string `json:"email"`
			Level string `json:"level"`
		} `json:"members"`
	}

	if rec := a.get("/api/p/bakery-blog/access", outsider); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider GET access = %d, want 404", rec.Code)
	}
	vPage := decode[productAccessResp](t, a.get("/api/p/bakery-blog/access", viewer))
	if vPage.CanManage || len(vPage.KnownUsers) != 0 || !slices.Equal(vPage.Operators, []string{"lan@example.com"}) || len(vPage.Members) != 2 {
		t.Fatalf("viewer access page mismatch: %+v", vPage)
	}
	ePage := decode[productAccessResp](t, a.get("/api/p/bakery-blog/access", editor))
	if !ePage.CanManage || len(ePage.KnownUsers) != 0 || ePage.Mail {
		t.Fatalf("non-operator editor should manage product without global knownUsers: %+v", ePage)
	}
	oPage := decode[productAccessResp](t, a.get("/api/p/bakery-blog/access", op))
	if !oPage.CanManage || !slices.Equal(oPage.KnownUsers, []string{"out@example.com"}) {
		t.Fatalf("operator access page knownUsers mismatch: %+v", oPage)
	}

	if _, _, err := a.acc.AskAccess("pending@example.com", access.AskOptions{Password: "pw-hash-1234"}); err != nil {
		t.Fatal(err)
	}
	pendRec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email": {"pending@example.com"},
		"level": {"viewer"},
	}, editor)
	if pendRec.Code != http.StatusBadRequest {
		t.Fatalf("non-operator inviting pending signup = %d %s, want 400", pendRec.Code, pendRec.Body.String())
	}
	stAfterPend, _ := a.acc.Read()
	if _, stillAsking := stAfterPend.Asking["pending@example.com"]; !stillAsking {
		t.Fatalf("non-operator cleared pending signup: %+v", stAfterPend.Asking)
	}

	tokensBefore := len(stAfterPend.Tokens)
	existRec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email": {"out@example.com"},
		"level": {"viewer"},
	}, editor)
	if existRec.Code != http.StatusOK {
		t.Fatalf("invite existing non-operator = %d %s", existRec.Code, existRec.Body.String())
	}
	if strings.Contains(existRec.Body.String(), "inviteLink") {
		t.Fatalf("inviting existing user leaked inviteLink in JSON: %s", existRec.Body.String())
	}
	stAfterExist, _ := a.acc.Read()
	if len(stAfterExist.Tokens) != tokensBefore {
		t.Fatalf("inviting existing user minted sign-in token: before=%d after=%d", tokensBefore, len(stAfterExist.Tokens))
	}
	if rec := a.post("/api/p/bakery-blog/access/level", url.Values{"email": {"out@example.com"}, "level": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("remove existing test user: %d", rec.Code)
	}

	deniedNewRec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email": {"alice@example.com"},
		"level": {"viewer"},
	}, editor)
	if deniedNewRec.Code != http.StatusForbidden {
		t.Fatalf("non-operator creating new account = %d %s, want 403", deniedNewRec.Code, deniedNewRec.Body.String())
	}
	if strings.Contains(deniedNewRec.Body.String(), "inviteLink") {
		t.Fatalf("denied invite leaked inviteLink: %s", deniedNewRec.Body.String())
	}
	stAfterDenied, _ := a.acc.Read()
	if len(stAfterDenied.Tokens) != tokensBefore {
		t.Fatalf("denied invite minted sign-in token: before=%d after=%d", tokensBefore, len(stAfterDenied.Tokens))
	}
	if _, created := stAfterDenied.Teams["bakery-blog"]["alice@example.com"]; created {
		t.Fatalf("denied invite added alice to team: %+v", stAfterDenied.Teams["bakery-blog"])
	}

	invRec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email": {"alice@example.com"},
		"level": {"viewer"},
	}, op)
	if invRec.Code != http.StatusOK {
		t.Fatalf("operator invite = %d %s", invRec.Code, invRec.Body.String())
	}
	invBody := decode[struct {
		Ok         bool   `json:"ok"`
		Updated    bool   `json:"updated"`
		InviteLink string `json:"inviteLink"`
		Notice     string `json:"notice"`
	}](t, invRec)
	if !invBody.Ok || invBody.Updated || !strings.HasPrefix(invBody.InviteLink, base+"/link?t=") {
		t.Fatalf("invite response without SMTP = %+v", invBody)
	}

	reinvRec := a.post("/api/p/bakery-blog/access/invite", url.Values{
		"email": {"alice@example.com"},
		"level": {"editor"},
	}, editor)
	if reinvRec.Code != http.StatusOK {
		t.Fatalf("re-invite = %d %s", reinvRec.Code, reinvRec.Body.String())
	}
	reinvBody := decode[struct {
		Updated bool `json:"updated"`
	}](t, reinvRec)
	if !reinvBody.Updated {
		t.Fatalf("re-invite should set updated=true: %+v", reinvBody)
	}

	globalAccess := decode[struct {
		Teams []struct {
			Product string `json:"product"`
			Members []struct {
				Email string `json:"email"`
				Level string `json:"level"`
			} `json:"members"`
		} `json:"teams"`
	}](t, a.get("/api/access", op))
	var aliceCount int
	var aliceLevel string
	for _, tm := range globalAccess.Teams {
		if tm.Product != "bakery-blog" {
			continue
		}
		for _, m := range tm.Members {
			if m.Email == "alice@example.com" {
				aliceCount++
				aliceLevel = m.Level
			}
		}
	}
	if aliceCount != 1 || aliceLevel != "editor" {
		t.Fatalf("/api/access not synchronized cleanly: count=%d level=%q teams=%+v", aliceCount, aliceLevel, globalAccess.Teams)
	}

	lvlRec := a.post("/api/p/bakery-blog/access/level", url.Values{
		"email": {"alice@example.com"},
		"level": {"viewer"},
	}, op)
	if lvlRec.Code != http.StatusOK {
		t.Fatalf("set level = %d %s", lvlRec.Code, lvlRec.Body.String())
	}

	rmRec := a.post("/api/p/bakery-blog/access/level", url.Values{
		"email": {"alice@example.com"},
		"level": {""},
	}, editor)
	if rmRec.Code != http.StatusOK {
		t.Fatalf("remove member = %d %s", rmRec.Code, rmRec.Body.String())
	}

	stAfterAll, _ := a.acc.Read()
	opUser := access.User{Email: "lan@example.com", Operator: true}
	for _, em := range []string{"ed@example.com", "view@example.com"} {
		if err := a.acc.SetProductMemberLevel(opUser, "bakery-blog", em, ""); err != nil {
			t.Fatalf("remove %s: %v", em, err)
		}
	}
	stEmpty, _ := a.acc.Read()
	if _, exists := stEmpty.Teams["bakery-blog"]; exists || len(stAfterAll.Teams["florist"]) == 0 {
		t.Fatalf("empty team map was not pruned from access.json: %+v", stEmpty.Teams)
	}
}

func TestProductShareOmitsInviteLinkWhenSMTPConfiguredAndEnforcesValidationAndAuth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h, err := record.Open(filepath.Join(dir, "home"))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "shop")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "product.json"), []byte(`{"name":"shop"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(bakeryReq, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(bakeryReq, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "t12")
	if err := exefile.Write(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	acc := access.Store{Dir: filepath.Join(h.Dir, "access")}
	log := &syncLog{}
	var mailed []string
	var mailMu sync.Mutex
	srv := (&ui.Server{
		Home:    h,
		Access:  acc,
		BaseURL: base,
		Log:     log,
		T12:     fake,
		Mail: func(to, subject, body string) error {
			mailMu.Lock()
			defer mailMu.Unlock()
			mailed = append(mailed, to)
			return nil
		},
	}).Handler()
	a := &app{t: t, srv: srv, acc: acc, home: h, log: log, origin: base}
	op := a.operator()
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	var opActor access.User
	for _, u := range st.Users {
		if u.Operator {
			opActor = u
			break
		}
	}
	vLink, err := a.acc.Invite(opActor, "shop", "view@example.com", access.Viewer, access.InviteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := a.acc.Redeem(vLink, "", "")
	if err != nil {
		t.Fatal(err)
	}

	okRec := a.post("/api/p/shop/access/invite", url.Values{"email": {"sam@example.com"}, "level": {"editor"}}, op)
	if okRec.Code != http.StatusOK {
		t.Fatalf("smtp invite = %d %s", okRec.Code, okRec.Body.String())
	}
	mailMu.Lock()
	mailedCopy := slices.Clone(mailed)
	mailMu.Unlock()
	if strings.Contains(okRec.Body.String(), "inviteLink") || len(mailedCopy) != 1 || mailedCopy[0] != "sam@example.com" {
		t.Fatalf("smtp invite should email link without exposing inviteLink in JSON: mailed=%v body=%s", mailedCopy, okRec.Body.String())
	}

	if rec := a.post("/api/p/shop/access/invite", url.Values{"email": {"x@example.com"}, "level": {"viewer"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer invite = %d, want 403", rec.Code)
	}
	if rec := a.post("/api/p/shop/access/level", url.Values{"email": {"sam@example.com"}, "level": {""}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer remove = %d, want 403", rec.Code)
	}

	csrfDenied := a.raw(http.MethodPost, "/api/p/shop/access/invite", url.Values{"email": {"x@example.com"}, "level": {"viewer"}}, op, map[string]string{
		"Origin": "http://evil.test",
	})
	if csrfDenied.Code != http.StatusForbidden {
		t.Fatalf("cross-origin invite = %d, want 403", csrfDenied.Code)
	}
	noToken := a.raw(http.MethodPost, "/api/p/shop/access/invite", url.Values{"email": {"x@example.com"}, "level": {"viewer"}}, op, map[string]string{
		"Origin": a.origin,
	})
	if noToken.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF token = %d, want 403", noToken.Code)
	}

	before, _ := a.acc.Read()
	for name, c := range map[string]struct {
		path string
		form url.Values
	}{
		"bad-email":          {"/api/p/shop/access/invite", url.Values{"email": {"not-an-email"}, "level": {"viewer"}}},
		"unknown-product":    {"/api/p/does-not-exist/access/invite", url.Values{"email": {"bob@example.com"}, "level": {"viewer"}}},
		"bad-level":          {"/api/p/shop/access/invite", url.Values{"email": {"bob@example.com"}, "level": {"admin"}}},
		"invite-operator":    {"/api/p/shop/access/invite", url.Values{"email": {"lan@example.com"}, "level": {"editor"}}},
		"bad-set-level":      {"/api/p/shop/access/level", url.Values{"email": {"sam@example.com"}, "level": {"owner"}}},
	} {
		rec := a.post(c.path, c.form, op)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	after, _ := a.acc.Read()
	if len(before.Teams["shop"]) != len(after.Teams["shop"]) {
		t.Fatalf("bad inputs modified teams: before=%v after=%v", before.Teams, after.Teams)
	}
}

func TestProductMembershipGrantsAcrossAllConversationsAndRevokesImmediately(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	c1, c2 := seedBakeryConversations(t, a, "ed1@example.com")

	ed1 := a.member(op, "ed1@example.com", "bakery-blog", "editor")
	ed2 := a.member(op, "ed2@example.com", "bakery-blog", "editor")
	view := a.member(op, "view@example.com", "bakery-blog", "viewer")

	for i, id := range []string{c1, c2} {
		if rec := a.get("/api/c/"+id+"/conversation", view); rec.Code != http.StatusOK {
			t.Fatalf("viewer GET %s = %d", id, rec.Code)
		}
		if rec := a.post("/api/c/"+id+"/answer", url.Values{"text": {"blocked"}}, view); rec.Code != http.StatusForbidden {
			t.Fatalf("viewer POST answer %s = %d, want 403", id, rec.Code)
		}
		if rec := a.post("/api/c/"+id+"/answer", url.Values{"text": {"collaborating"}}, ed2); rec.Code != http.StatusOK {
			t.Fatalf("product editor POST answer %s = %d %s", id, rec.Code, rec.Body.String())
		}
		a.callsAfter(2*i+1, ed2, "/api/c/"+id)
		if rec := a.post("/api/c/"+id+"/confirm", url.Values{"name": {"bakery-blog"}}, ed2); rec.Code != http.StatusOK {
			t.Fatalf("product editor POST confirm %s = %d %s", id, rec.Code, rec.Body.String())
		}
		a.callsAfter(2*i+2, ed2, "/api/c/"+id)
	}

	if rec := a.post("/api/p/bakery-blog/access/level", url.Values{"email": {"ed1@example.com"}, "level": {"viewer"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("downgrade opener: %d %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{c1, c2} {
		if rec := a.get("/api/c/"+id+"/conversation", ed1); rec.Code != http.StatusOK {
			t.Fatalf("downgraded opener read %s = %d, want 200", id, rec.Code)
		}
		for _, actPath := range []string{"/answer", "/confirm", "/build"} {
			if rec := a.post("/api/c/"+id+actPath, url.Values{"text": {"x"}}, ed1); rec.Code != http.StatusForbidden {
				t.Fatalf("downgraded opener POST %s%s = %d, want 403", id, actPath, rec.Code)
			}
		}
	}

	if rec := a.post("/api/p/bakery-blog/access/level", url.Values{"email": {"ed1@example.com"}, "level": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("remove opener: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.get("/api/p/bakery-blog", ed1); rec.Code != http.StatusNotFound {
		t.Fatalf("removed member GET product = %d, want 404", rec.Code)
	}
	for _, id := range []string{c1, c2} {
		if rec := a.get("/api/c/"+id+"/conversation", ed1); rec.Code != http.StatusNotFound {
			t.Fatalf("removed opener GET %s = %d, want 404", id, rec.Code)
		}
	}
	homeBody := decode[homePayload](t, a.get("/api/home", ed1))
	if len(homeBody.ids()) != 0 {
		t.Fatalf("removed opener still sees conversations on /api/home: %v", homeBody.ids())
	}
}

func TestConcurrentProductShareEditsSerializeAndAuditActor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "editor")
	a.member(op, "c2@example.com", "florist", "viewer")
	a.member(op, "c4@example.com", "florist", "viewer")

	emails := []string{"c1@example.com", "c2@example.com", "c3@example.com", "c4@example.com"}
	var wg sync.WaitGroup
	for i, em := range emails {
		actorSess := op
		if i%2 == 1 {
			actorSess = ed
		}
		wg.Go(func() {
			rec := a.post("/api/p/bakery-blog/access/invite", url.Values{"email": {em}, "level": {"viewer"}}, actorSess)
			if rec.Code != http.StatusOK {
				t.Errorf("concurrent invite %s = %d %s", em, rec.Code, rec.Body.String())
			}
		})
	}
	wg.Wait()

	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, em := range emails {
		if st.Teams["bakery-blog"][em] != "viewer" {
			t.Fatalf("missing concurrently invited member %s: %v", em, st.Teams["bakery-blog"])
		}
	}

	auditEntries, err := store.ReadJSONLinesAs[map[string]any](filepath.Join(a.acc.Dir, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var sawEditorActor bool
	for _, ent := range auditEntries {
		if ent["action"] == "invite" && ent["product"] == "bakery-blog" && ent["by"] == "ed@example.com" {
			sawEditorActor = true
		}
	}
	if !sawEditorActor {
		t.Fatalf("expected audit entry attributed to ed@example.com, got %v", auditEntries)
	}
}
