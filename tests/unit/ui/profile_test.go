package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func TestAccountProfileOnboardingSessionAndObserverEndpoints(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "editor")

	if unauth := a.get("/api/account/profile", ""); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/account/profile = %d, want 401", unauth.Code)
	}

	sess := decode[struct {
		SignedIn        bool
		NeedsOnboarding bool
		ProfileReady    bool
		DisplayName     string
	}](t, a.get("/api/session", op))
	if !sess.SignedIn || !sess.NeedsOnboarding || sess.ProfileReady || sess.DisplayName != "" {
		t.Fatalf("initial operator session = %+v", sess)
	}

	obsBefore := decode[struct {
		ProfileReady bool
	}](t, a.get("/api/observer", op))
	if obsBefore.ProfileReady {
		t.Fatalf("initial /api/observer = %+v, want profileReady=false", obsBefore)
	}

	profView := decode[struct {
		Email           string
		NeedsOnboarding bool
		ProfileReady    bool
		Limits          struct{ Short, Long, Sample, Colors int }
	}](t, a.get("/api/account/profile", op))
	if profView.Email != "lan@example.com" || !profView.NeedsOnboarding || profView.ProfileReady || profView.Limits.Sample != access.MaxSampleLen {
		t.Fatalf("GET /api/account/profile = %+v", profView)
	}

	badRec := a.post("/api/account/profile", url.Values{
		"displayName":    {strings.Repeat("x", access.MaxShortFieldLen+1)},
		"favoriteColors": {"not-hex"},
	}, op)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid profile status = %d %s, want 400", badRec.Code, badRec.Body.String())
	}
	badBody := decode[struct {
		Error  string
		Fields map[string]string
	}](t, badRec)
	if badBody.Fields["displayName"] == "" || badBody.Fields["favoriteColors"] == "" {
		t.Fatalf("expected inline field errors, got %+v", badBody)
	}

	okRec := a.post("/api/account/profile", url.Values{
		"displayName":        {"Lan Nguyen"},
		"role":               {"Founder"},
		"writingTone":        {"Concise and editorial"},
		"conciseness":        {"brief"},
		"formality":          {"neutral"},
		"tradeoffPriority":   {"Simplicity first"},
		"decisionHeuristics": {"Avoid nested settings menus"},
		"favoriteColors":     {"#2563EB", "#059669"},
		"visualMood":         {"Warm editorial"},
		"themeTone":          {"light"},
		"observerMayAnswer":  {"Copy and visual direction"},
		"observerMustWait":   {"Billing changes"},
	}, op)
	if okRec.Code != http.StatusOK {
		t.Fatalf("POST /api/account/profile = %d %s", okRec.Code, okRec.Body.String())
	}

	sessAfter := decode[struct {
		NeedsOnboarding bool
		ProfileReady    bool
		DisplayName     string
	}](t, a.get("/api/session", op))
	if sessAfter.NeedsOnboarding || !sessAfter.ProfileReady || sessAfter.DisplayName != "Lan Nguyen" {
		t.Fatalf("session after profile save = %+v", sessAfter)
	}

	obsAfter := decode[struct{ ProfileReady bool }](t, a.get("/api/observer", op))
	if !obsAfter.ProfileReady {
		t.Fatalf("observer profileReady = false after save")
	}

	skipRec := a.post("/api/account/onboarding/skip", nil, editor)
	if skipRec.Code != http.StatusOK {
		t.Fatalf("POST /api/account/onboarding/skip = %d %s", skipRec.Code, skipRec.Body.String())
	}
	edSess := decode[struct {
		NeedsOnboarding bool
		ProfileReady    bool
	}](t, a.get("/api/session", editor))
	if edSess.NeedsOnboarding || edSess.ProfileReady {
		t.Fatalf("editor session after skip = %+v", edSess)
	}

	if edRec := a.post("/api/account/profile", url.Values{"displayName": {"Ed Form"}, "favoriteColors": {"#111111"}}, editor); edRec.Code != http.StatusOK {
		t.Fatalf("editor profile save = %d %s", edRec.Code, edRec.Body.String())
	}

	if _, err := a.acc.DB.Exec(t.Context(), `UPDATE documents SET doc = '[]'::jsonb WHERE kind = 'user-profile' AND key = $1`, "editor@example.com"); err != nil {
		t.Fatal(err)
	}
	degraded := decode[struct {
		ProfileReady bool
		Warning      string
	}](t, a.get("/api/account/profile", editor))
	if degraded.ProfileReady || degraded.Warning == "" {
		t.Fatalf("expected graceful degradation warning on corrupt profile, got %+v", degraded)
	}
}
