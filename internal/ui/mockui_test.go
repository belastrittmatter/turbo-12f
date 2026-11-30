package ui

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func sampleMock(template, mood string) rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: template, Mood: mood, Font: "rounded", Brand: "Midnight 2027",
		Theme: rolecontext.MockTheme{
			Background: "#12062b", Surface: "#24104d", Text: "#fff7e0", Muted: "#c9b8ff",
			Primary: "#7c3aed", Secondary: "#ec4899", Accent: "#fbbf24",
		},
		Screens: []rolecontext.MockScreen{
			{
				ID: "home", Name: "Home", Eyebrow: "Happy New Year", Headline: "Welcome <script>alert(1)</script> 2027", Tagline: "Count down with us.", Cta: "Join the party", Target: "2027-01-01T00:00:00",
				Items: []rolecontext.MockItem{
					{Title: "Fireworks", Text: "Over the harbour", Meta: "00:00", Emoji: "🎆"},
					{Title: "Toast", Text: "Sparkling cider", Meta: "00:05"},
					{Title: "Party", Text: "Dancing until dawn", Meta: "01:00", Emoji: "🪩"},
				},
			},
			{ID: "rsvp", Name: "RSVP", Headline: "Save your seat", Items: []rolecontext.MockItem{{Title: "Guest list", Meta: "42"}}},
		},
	}
}

func TestEveryTemplateRendersAColorfulSelfContainedPage(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	urlRe := regexp.MustCompile(`(?i)(https?:)?//[a-z0-9.-]+\.[a-z]{2,}|url\([^#]|@import|<link|<img|<iframe|<form`)
	for _, tpl := range rolecontext.MockTemplates {
		for _, mood := range rolecontext.MockMoods {
			spec := sampleMock(tpl, mood)
			for _, scr := range []string{"home", "rsvp"} {
				for _, device := range []string{"desktop", "tablet", "mobile"} {
					for _, design := range []string{"", designCircuit, designPaddock, designPitWall, designBrand} {
						doc := renderMockUI(spec, scr, device, design, "NONCE123", now)
						name := tpl + "/" + mood + "/" + scr + "/" + device + "/" + design
						if !strings.HasPrefix(doc, "<!doctype html>") || !strings.Contains(doc, `<script nonce="NONCE123">`) {
							t.Fatalf("%s: not a document with the nonced script", name)
						}
						if m := urlRe.FindString(doc); m != "" {
							t.Fatalf("%s: the page reaches outside itself: %q", name, m)
						}
						if strings.Contains(doc, "<script>alert") || strings.Contains(doc, "alert(1)</script>") {
							t.Fatalf("%s: the headline was not escaped", name)
						}
						if !strings.Contains(doc, "<h1") {
							t.Fatalf("%s: no headline in the page", name)
						}
						if device != "desktop" && !strings.Contains(doc, `data-device="`+device+`"`) {
							t.Fatalf("%s: device missing", name)
						}
						if design == designBrand && (!strings.Contains(doc, "<svg") && !strings.Contains(doc, "data-layout=") || !strings.Contains(doc, "#7c3aed")) {
							t.Fatalf("%s: the brand design lost the factory's palette", name)
						}
						if design == designCircuit && (!strings.Contains(doc, "--primary:#ff96ff") || strings.Contains(doc, "--primary:#7c3aed")) {
							t.Fatalf("%s: the circuit design is not drawn in the turbo-12f tokens", name)
						}
					}
				}
			}
		}
	}
}

func TestACountdownIsAFestiveFullPageClockOnItsTarget(t *testing.T) {
	now := time.Date(2026, 12, 30, 22, 30, 15, 0, time.UTC)
	doc := renderMockUI(sampleMock(rolecontext.TemplateCountdown, "festive"), "home", "desktop", "", "n", now)
	for _, want := range []string{
		`class="clock"`, `data-target="2027-01-01T00:00:00"`, `data-u="d">01<`, `data-u="h">01<`, `data-u="m">29<`, `data-u="s">45<`,
		"Happy New Year", "Join the party", "🎆", `<line `, `<rect `, `min-height:100vh`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the countdown lacks %q", want)
		}
	}
	empty := sampleMock(rolecontext.TemplateCountdown, "festive")
	empty.Screens[0].Target = ""
	if doc := renderMockUI(empty, "home", "desktop", "", "n", now); !strings.Contains(doc, `data-target="2027-01-01T00:00:00"`) {
		t.Error("a countdown without a target does not count to the next New Year")
	}
}

func TestAnUnreadableColorNeverReachesTheStylesheet(t *testing.T) {
	spec := sampleMock(rolecontext.TemplateLanding, "calm")
	spec.Theme.Primary = "red;} body{display:none"
	doc := renderMockUI(spec, "home", "desktop", "", "n", time.Now())
	if strings.Contains(doc, "display:none") {
		t.Fatal("a color was written into the stylesheet unchecked")
	}
}

func mockTestServer(t *testing.T) (*Server, viewer, string) {
	t.Helper()
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: home, Access: access.Open(home.DB), BaseURL: "https://t12.example.com"}
	id := "r-20261129-101500-cd34"
	if _, err := home.Create(id, map[string]any{"title": "Countdown", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	return srv, viewer{User: access.User{Email: "op@example.com", Operator: true}}, id
}

func postMock(t *testing.T, srv *Server, h handler, v viewer, id, comment string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/c/"+id+"/mock-ui/comments", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", id)
	req.SetPathValue("comment", comment)
	rec := httptest.NewRecorder()
	h(rec, req, v)
	return rec
}

func TestPinsAreSavedResolvedAndDeletedAndShownOnTheMock(t *testing.T) {
	srv, v, id := mockTestServer(t)
	form := url.Values{
		"screen": {"home"}, "device": {"mobile"}, "selector": {"body > main:nth-of-type(1) > h1:nth-of-type(1)"}, "label": {"Welcome"},
		"x": {"0.4"}, "y": {"0.6"}, "page_x": {"0.3"}, "page_y": {"0.1"}, "view_w": {"390"}, "view_h": {"1100"}, "note": {"Make the title gold"},
	}
	rec := postMock(t, srv, srv.addMockUIComment, v, id, "", form)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"n":1`) || !strings.Contains(rec.Body.String(), "Make the title gold") {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	bad := url.Values{"device": {"mobile"}, "note": {"x"}}
	if rec := postMock(t, srv, srv.addMockUIComment, v, id, "", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("a pin without a spot: %d", rec.Code)
	}
	events, err := srv.Home.Events(id)
	if err != nil {
		t.Fatal(err)
	}
	comments := rolecontext.FoldMockComments(events)
	if len(comments) != 1 || comments[0].X != 0.4 || comments[0].ViewW != 390 || comments[0].By != "op@example.com" {
		t.Fatalf("comments %+v", comments)
	}
	cid := comments[0].ID

	if rec := postMock(t, srv, srv.resolveMockUIComment, v, id, cid, url.Values{"resolved": {"1"}}); rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	events, _ = srv.Home.Events(id)
	if got := rolecontext.FoldMockComments(events); !got[0].Resolved {
		t.Fatalf("not resolved: %+v", got)
	}
	if rec := postMock(t, srv, srv.resolveMockUIComment, v, id, cid, url.Values{"resolved": {"0"}}); rec.Code != http.StatusOK {
		t.Fatalf("reopen: %d", rec.Code)
	}
	if rec := postMock(t, srv, srv.deleteMockUIComment, v, id, cid, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d", rec.Code)
	}
	events, _ = srv.Home.Events(id)
	if got := rolecontext.FoldMockComments(events); len(got) != 0 {
		t.Fatalf("not deleted: %+v", got)
	}
	if rec := postMock(t, srv, srv.deleteMockUIComment, v, id, cid, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", rec.Code)
	}
	if rec := postMock(t, srv, srv.sendMockUIComments, v, id, "", nil); rec.Code != http.StatusConflict {
		t.Fatalf("sending nothing: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTheFrameIsItsOwnSandboxedDocumentWithItsOwnPolicy(t *testing.T) {
	srv, v, id := mockTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/c/"+id+"/mock-ui/frame?screen=home&device=mobile", nil)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	srv.mockUIFrame(rec, req, v)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("a conversation with no draft has no mock: %d", rec.Code)
	}

	spec := sampleMock(rolecontext.TemplateCountdown, "festive")
	doc := renderMockUI(spec, "home", "mobile", "", "abc", time.Now())
	if body := rec.Body.String(); !strings.Contains(body, "There is no mock to show yet") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("a frame with no mock must say so in the page, not answer JSON or nothing: %q", body)
	}

	rec = httptest.NewRecorder()
	h := rec.Header()
	h.Set("Content-Security-Policy", "x")
	srv.writeMockFrame(rec, doc, "abc")
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'nonce-abc'", "sandbox allow-scripts", "frame-ancestors 'self'", "form-action 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("frame CSP %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "connect-src") {
		t.Errorf("frame CSP %q lets the mock reach the app", csp)
	}
	if rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("frame headers %v", rec.Header())
	}
}

func TestNoFrameIsEverABlankPage(t *testing.T) {
	spec := sampleMock(rolecontext.TemplateDashboard, "calm")
	spec.Screens = nil
	for _, device := range []string{"desktop", "tablet", "mobile"} {
		doc := renderMockUI(spec, "", device, "", "n", time.Now())
		if !strings.Contains(doc, "no screens to show yet") {
			t.Errorf("%s: a mock without screens drew %q instead of saying why", device, doc)
		}
	}
	spec = sampleMock(rolecontext.TemplateDashboard, "calm")
	spec.Screens = []rolecontext.MockScreen{{ID: "home", Name: "Home"}}
	doc := renderMockUI(spec, "an-id-that-was-removed", "desktop", "", "n", time.Now())
	if !strings.Contains(doc, "<h1>") || !strings.Contains(doc, "Home") {
		t.Errorf("an unknown screen must draw the first screen: %q", doc)
	}
}

func TestEveryShapeOfMockDrawsAPageThatIsNotBlank(t *testing.T) {
	for _, tpl := range append(append([]string{}, rolecontext.MockTemplates...), "an-unknown-template") {
		for _, mood := range []string{"calm", "an-unknown-mood"} {
			for _, items := range []int{0, 3, 13} {
				for _, screens := range []int{1, 6} {
					spec := rolecontext.MockUISpec{Template: tpl, Mood: mood, Font: "an-unknown-font"}
					for s := 0; s < screens; s++ {
						sc := rolecontext.MockScreen{ID: "s" + strconv.Itoa(s)}
						for i := 0; i < items; i++ {
							sc.Items = append(sc.Items, rolecontext.MockItem{Title: "item", Meta: "1"})
						}
						spec.Screens = append(spec.Screens, sc)
					}
					doc := renderMockUI(spec, "s0", "desktop", "", "n", time.Now())
					if !strings.Contains(doc, "<body") || !strings.Contains(doc, "<h1") {
						t.Fatalf("%s/%s items=%d screens=%d drew no page: %.200q", tpl, mood, items, screens, doc)
					}
				}
			}
		}
	}
}
