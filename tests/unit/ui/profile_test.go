package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestAccountProfileOnboardingSessionAndObserverEndpoints(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "developer")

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
		Limits          struct{ Short, Long, Learned int }
	}](t, a.get("/api/account/profile", op))
	if profView.Email != "lan@example.com" || !profView.NeedsOnboarding || profView.ProfileReady || profView.Limits.Learned != access.MaxLearnedLen {
		t.Fatalf("GET /api/account/profile = %+v", profView)
	}

	badRec := a.post("/api/account/profile", url.Values{
		"displayName": {strings.Repeat("x", access.MaxShortFieldLen+1)},
		"askStyle":    {"shout"},
	}, op)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid profile status = %d %s, want 400", badRec.Code, badRec.Body.String())
	}
	badBody := decode[struct {
		Error  string
		Fields map[string]string
	}](t, badRec)
	if badBody.Fields["displayName"] == "" || badBody.Fields["askStyle"] == "" {
		t.Fatalf("expected inline field errors, got %+v", badBody)
	}

	okRec := a.post("/api/account/profile", url.Values{
		"displayName":       {"Lan Nguyen"},
		"role":              {"Founder"},
		"tradeoffPriority":  {"Simple over feature-rich"},
		"riskTolerance":     {"careful"},
		"askStyle":          {"recommend"},
		"alwaysAccept":      {"Copy tweaks"},
		"nonNegotiables":    {"Losing data"},
		"observerMayAnswer": {"Copy and visual direction"},
		"observerMustWait":  {"Billing changes"},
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

	if edRec := a.post("/api/account/profile", url.Values{"displayName": {"Ed Form"}, "riskTolerance": {"bold"}}, editor); edRec.Code != http.StatusOK {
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

func TestLearnedSuggestionsAreConfirmedEditedAndDismissedByThePerson(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	if unauth := a.get("/api/account/learned", ""); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/account/learned = %d, want 401", unauth.Code)
	}
	page := decode[struct {
		Confirmed   []access.LearnedItem
		Suggestions []access.Suggestion
		Answers     int
	}](t, a.get("/api/account/learned", op))
	if page.Confirmed == nil || page.Suggestions == nil || page.Answers != 0 {
		t.Fatalf("a person with no answers yet sees empty lists, got %+v", page)
	}

	if rec := a.post("/api/account/learned", url.Values{"action": {"confirm"}, "id": {"follows-recommendation"}, "text": {"I go with the recommendation."}}, op); rec.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/account/learned", url.Values{"action": {"confirm"}, "id": {"follows-recommendation"}, "text": {"I usually go with the recommendation."}}, op); rec.Code != http.StatusOK {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/account/learned", url.Values{"action": {"confirm"}, "id": {"Bad Id"}, "text": {"x"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id = %d, want 400", rec.Code)
	}
	if rec := a.post("/api/account/learned", url.Values{"action": {"confirm"}, "id": {"ok-id"}, "text": {" "}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty text = %d, want 400", rec.Code)
	}
	if rec := a.post("/api/account/learned", url.Values{"action": {"shrug"}, "id": {"ok-id"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown action = %d, want 400", rec.Code)
	}

	// Saving the profile form keeps what was learned.
	if rec := a.post("/api/account/profile", url.Values{"riskTolerance": {"balanced"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("profile save = %d %s", rec.Code, rec.Body.String())
	}
	page = decode[struct {
		Confirmed   []access.LearnedItem
		Suggestions []access.Suggestion
		Answers     int
	}](t, a.get("/api/account/learned", op))
	if len(page.Confirmed) != 1 || page.Confirmed[0].Text != "I usually go with the recommendation." {
		t.Fatalf("confirmed after edit and profile save = %+v", page.Confirmed)
	}

	if rec := a.post("/api/account/learned", url.Values{"action": {"dismiss"}, "id": {"follows-recommendation"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("dismiss = %d %s", rec.Code, rec.Body.String())
	}
	page = decode[struct {
		Confirmed   []access.LearnedItem
		Suggestions []access.Suggestion
		Answers     int
	}](t, a.get("/api/account/learned", op))
	if len(page.Confirmed) != 0 {
		t.Fatalf("a forgotten item is gone, got %+v", page.Confirmed)
	}
}

func TestTheObserverLearnsFromTheAnswersOfThePersonOnly(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	if _, err := a.home.Create(req, map[string]any{"title": "Palettes", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		pick, by := "Warm", "lan@example.com"
		if i == 5 {
			pick = "Cool"
		}
		if i == 4 {
			by = "someone-else@example.com"
		}
		q := "Which palette " + string(rune('a'+i)) + "?"
		if _, err := a.home.Append(req, record.Event{Lane: "t1", Role: "engineer", Type: record.EvQuestion, Detail: map[string]any{"question": q, "recommended": "Warm", "options": []any{"Warm", "Cool"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.home.Append(req, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"text": pick, "by": by}}); err != nil {
			t.Fatal(err)
		}
	}
	page := decode[struct {
		Suggestions []access.Suggestion
		Answers     int
	}](t, a.get("/api/account/learned", op))
	if page.Answers != 5 {
		t.Fatalf("the person answered 5 of the 6 questions, got %d", page.Answers)
	}
	found := false
	for _, s := range page.Suggestions {
		found = found || (s.ID == "follows-recommendation" && strings.Contains(s.Text, "4 of 5"))
	}
	if !found {
		t.Fatalf("expected a follows-recommendation suggestion (4 of 5), got %+v", page.Suggestions)
	}
}
