package access

import (
	"slices"
	"strings"
	"testing"
)

func TestABioIsOneShortLineAndAtMostSixPinsWithoutRepeats(t *testing.T) {
	got, err := CleanPublicProfile(PublicProfile{Bio: "  Builds\n  bakeries ", Pinned: []string{" shop ", "", "shop", "blog"}})
	if err != nil || got.Bio != "Builds bakeries" || !slices.Equal(got.Pinned, []string{"shop", "blog"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := CleanPublicProfile(PublicProfile{Bio: strings.Repeat("é", MaxBioRunes+1)}); err == nil {
		t.Error("a bio over the limit was accepted")
	}
	if _, err := CleanPublicProfile(PublicProfile{Pinned: []string{"a", "b", "c", "d", "e", "f", "g"}}); err == nil {
		t.Error("seven pins were accepted")
	}
	if p, err := CleanPublicProfile(PublicProfile{Pinned: []string{"a", "a", "b", "c", "d", "e", "f"}}); err != nil || len(p.Pinned) != 6 {
		t.Errorf("repeats do not count against the limit: %+v %v", p, err)
	}
}

func TestAPublicProfileIsKeptPerAccountAndGoesWithIt(t *testing.T) {
	s, op := newAccountStore(t)
	kim := addPasswordless(t, s, op, "kim@example.com")
	if p, err := s.ReadPublicProfile(kim.Email); err != nil || p.Bio != "" || p.Pinned != nil {
		t.Fatalf("a new account has an empty page: %+v %v", p, err)
	}
	if err := s.SavePublicProfile(kim.Email, PublicProfile{Bio: "hello", Pinned: []string{"shop"}}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ReadPublicProfile("KIM@example.com"); p.Bio != "hello" || !slices.Equal(p.Pinned, []string{"shop"}) {
		t.Fatalf("read back: %+v", p)
	}
	if err := s.DeleteAccount(kim); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ReadPublicProfile(kim.Email); p.Bio != "" {
		t.Errorf("the page outlived the account: %+v", p)
	}
}

func TestMeCannotBeClaimedAsAHandle(t *testing.T) {
	s, op := newAccountStore(t)
	if err := s.SetHandle(op, "me"); err == nil {
		t.Error("@me was claimed: /u/me stands for the viewer")
	}
	if ok, _, _ := mustRead(t, s).CheckHandle(op.Email, "me"); ok {
		t.Error("the handle check offers @me")
	}
}
