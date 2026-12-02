package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
)

type integrationsEnvResp struct {
	KeyEnvironments []string `json:"keyEnvironments"`
	Vars            []struct {
		Name       string `json:"name"`
		RequiredBy string `json:"requiredBy"`
	} `json:"vars"`
	Integrations []struct {
		Provider string `json:"provider"`
		Name     string `json:"name"`
		Ready    bool   `json:"ready"`
		KeysURL  string `json:"keysUrl"`
		Path     string `json:"path"`
		Vars     []struct {
			Name    string   `json:"name"`
			Missing []string `json:"missing"`
		} `json:"vars"`
		Callbacks []struct{ Label, URL string } `json:"callbacks"`
	} `json:"integrations"`
}

type inboxResp struct {
	Inbox []struct {
		Request string   `json:"request"`
		What    string   `json:"what"`
		Kind    string   `json:"kind"`
		Vars    []string `json:"vars"`
		Link    string   `json:"link"`
	} `json:"inbox"`
}

func TestAMissingIntegrationKeyIsAnAmberNeedAndTheSettingsNameWhereToGetIt(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv("T12_TRY_DOMAIN", "try.example.test")
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "developer")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "ed@example.com")
	store := projectenv.Open(a.home)
	google := integrations.Integration{Provider: "google", Use: "People sign in with their Google account", Auth: integrations.OAuthApp,
		EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}}
	if err := store.SetIntegrations("bakery-blog", req, []integrations.Integration{google}); err != nil {
		t.Fatal(err)
	}

	need := func() (found bool, vars []string, link string) {
		for _, it := range decode[inboxResp](t, a.get("/api/p/bakery-blog", ed)).Inbox {
			if it.Kind == "key" && it.Request == req {
				if it.What != "Add your Google key" {
					t.Fatalf("the need reads %q", it.What)
				}
				return true, it.Vars, it.Link
			}
		}
		return false, nil, ""
	}
	found, vars, link := need()
	if !found || strings.Join(vars, ",") != "GOOGLE_CLIENT_ID,GOOGLE_CLIENT_SECRET" || link != "/p/bakery-blog/env" {
		t.Fatalf("a missing key must be a need with the exact names and the settings link: %v %v %q", found, vars, link)
	}

	page := decode[integrationsEnvResp](t, a.get("/api/p/bakery-blog/env", ed))
	if len(page.Integrations) != 1 || page.Integrations[0].Ready || page.Integrations[0].KeysURL == "" ||
		strings.Join(page.KeyEnvironments, ",") != "preview,production" {
		t.Fatalf("settings before the keys: %+v", page)
	}
	cb := page.Integrations[0].Callbacks
	if len(cb) != 1 || cb[0].Label != "Test site" || cb[0].URL != "https://bakery-blog.try.example.test/api/auth/google/callback" {
		t.Fatalf("the test site callback to register: %+v (the live site has no address before its first deploy)", cb)
	}
	if got := page.Integrations[0].Vars[0].Missing; strings.Join(got, ",") != "preview,production" {
		t.Fatalf("missing in %v", got)
	}

	const secret = "sentinel-google-secret-5d81"
	for _, name := range []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"} {
		if rec := a.post("/api/p/bakery-blog/env", url.Values{"name": {name}, "value": {secret}, "environments": {"preview,production"}}, ed); rec.Code != http.StatusOK {
			t.Fatalf("saving %s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if found, _, _ := need(); found {
		t.Fatal("the need stays after both keys are saved")
	}
	rec := a.get("/api/p/bakery-blog/env", ed)
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("the settings page returned a key value: %s", rec.Body.String())
	}
	page = decode[integrationsEnvResp](t, rec)
	if !page.Integrations[0].Ready || len(page.Vars) != 2 || page.Vars[0].RequiredBy != "Google" {
		t.Fatalf("settings after the keys: %+v", page)
	}
}
