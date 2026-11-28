package ui_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestTheFullTitleIsTheFirstThingThePersonWroteAndFallsBackToTheTitle(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	long := "# I want a blog for my **bakery**\n\n" + strings.Repeat("with many words ", 80)
	for _, text := range []string{long, "A second message that is not the title"} {
		if _, err := a.home.Append(bakeryReq, record.Event{Type: record.EvInput, Detail: map[string]any{"text": text}}); err != nil {
			t.Fatal(err)
		}
	}
	type withFull struct {
		Title, FullTitle string
	}
	page := decode[withFull](t, a.get("/api/r/"+bakeryReq, op))
	if !strings.HasPrefix(page.FullTitle, "I want a blog for my bakery with many words") || strings.ContainsAny(page.FullTitle, "#*\n") {
		t.Errorf("page full title %q", page.FullTitle)
	}
	if n := len([]rune(page.FullTitle)); n != 600 || !strings.HasSuffix(page.FullTitle, "…") {
		t.Errorf("full title has %d characters and ends %q", n, page.FullTitle[len(page.FullTitle)-4:])
	}
	if page.Title == page.FullTitle {
		t.Errorf("the title %q was not shortened", page.Title)
	}
	florist := decode[withFull](t, a.get("/api/r/"+floristReq, op))
	if florist.FullTitle != florist.Title || florist.Title == "" {
		t.Errorf("a request without input: %+v", florist)
	}
	home := decode[struct {
		Requests []struct{ ID, Title, FullTitle string }
	}](t, a.get("/api/home", op))
	got := map[string]string{}
	for _, r := range home.Requests {
		got[r.ID] = r.FullTitle
	}
	if got[bakeryReq] != page.FullTitle || got[floristReq] != florist.Title {
		t.Errorf("home rows %v", got)
	}
}

func TestTheTitleIsTheDraftTitleElseTheFirstSentenceCutShort(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	long := "Hi there. I want a shop for my florist business. " + strings.Repeat("It takes wedding orders ", 10)
	if _, err := a.home.Append(floristReq, record.Event{Type: record.EvRequestOpened, Detail: map[string]any{"title": long}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Blob(bakeryReq, "context/state.json", []byte(`{"messages":[],"draft":{"id":"c1","title":"Reader comments","why":""}}`)); err != nil {
		t.Fatal(err)
	}
	type titled struct{ Title, FullTitle string }
	if got := decode[titled](t, a.get("/api/r/"+floristReq, op)); got.Title != "Hi there. I want a shop for my florist business" || !strings.HasPrefix(got.FullTitle, long[:60]) {
		t.Errorf("first sentence: %+v", got)
	}
	if got := decode[titled](t, a.get("/api/r/"+bakeryReq, op)); got.Title != "Reader comments" {
		t.Errorf("draft title: %+v", got)
	}
	if _, err := a.home.Append(floristReq, record.Event{Type: record.EvRequestOpened, Detail: map[string]any{"title": strings.Repeat("word ", 40)}}); err != nil {
		t.Fatal(err)
	}
	if got := decode[titled](t, a.get("/api/r/"+floristReq, op)); len([]rune(got.Title)) > 80 || !strings.HasSuffix(got.Title, "word…") {
		t.Errorf("no sentence end: %q", got.Title)
	}
}
