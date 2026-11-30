package access

import (
	"errors"
	"strings"
	"testing"
)

func TestAnAvatarIsAGeneratedOneAnUploadedOneOrNothing(t *testing.T) {
	s, op := newAccountStore(t)
	kim := addPasswordless(t, s, op, "kim@example.com")
	for _, bad := range []string{"preset:nope", "blob:xyz", "http://evil.test/a.png", "blob:" + strings.Repeat("g", 64), "data:image/png;base64,AAAA"} {
		if err := s.SetAvatar(kim, bad); err == nil {
			t.Errorf("%q was accepted as an avatar", bad)
		}
	}
	sha := strings.Repeat("ab", 32)
	for _, ok := range []string{"preset:apex", "blob:" + sha, ""} {
		if err := s.SetAvatar(kim, ok); err != nil {
			t.Fatalf("%q: %v", ok, err)
		}
		if got := userOf(t, s, "kim@example.com").Avatar; got != ok {
			t.Fatalf("avatar = %q, want %q", got, ok)
		}
	}
}

func TestOnlyATeamOwnerChangesTheIconAndTheNameIsBounded(t *testing.T) {
	s, ada, kim, _ := teamWithAdmin(t)
	if err := s.SetTeamIcon(kim, "bakery", "preset:podium"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a stranger changed the icon: %v", err)
	}
	if err := s.SetTeamIcon(ada, "bakery", "preset:podium"); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, s).Workspaces["bakery"].Icon; got != "preset:podium" {
		t.Fatalf("icon = %q", got)
	}
	if err := s.SetTeamIcon(ada, "bakery", "preset:missing"); err == nil {
		t.Fatal("an unknown icon was accepted")
	}
	if _, err := s.UpdateTeam(ada, "bakery", "Bakery & Cafe", "d"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got := mustRead(t, s).Workspaces["bakery"]; got.Name != "Bakery & Cafe" || got.Icon != "preset:podium" {
		t.Fatalf("after rename: %+v", got)
	}
	if _, err := s.UpdateTeam(ada, "bakery", strings.Repeat("x", MaxTeamNameRunes+1), ""); err == nil {
		t.Fatal("a very long team name was accepted")
	}
}

func TestAHandleIsUniqueValidatedAndNeverImpersonatesTheFactory(t *testing.T) {
	s, op := newAccountStore(t)
	kim := addPasswordless(t, s, op, "kim@example.com")
	lee := addPasswordless(t, s, op, "lee@example.com")
	if err := s.SetHandle(kim, "@Kim"); err != nil {
		t.Fatal(err)
	}
	st := mustRead(t, s)
	if ok, reason, sug := st.CheckHandle(lee.Email, "kim"); ok || reason == "" || sug != "kim-2" {
		t.Fatalf("a taken handle: ok=%v reason=%q suggestion=%q", ok, reason, sug)
	}
	if ok, _, _ := st.CheckHandle(kim.Email, "kim"); !ok {
		t.Fatal("a person cannot keep their own handle")
	}
	for _, bad := range []string{"k", "-kim", "kim name", "KIM!", strings.Repeat("a", 31), "admin", "operator", "everyone"} {
		if ok, _, _ := st.CheckHandle(lee.Email, bad); ok {
			t.Errorf("handle %q was accepted", bad)
		}
		if err := s.SetHandle(lee, bad); err == nil {
			t.Errorf("SetHandle accepted %q", bad)
		}
	}
	if err := s.SetHandle(lee, "KIM"); err == nil {
		t.Fatal("a handle that differs only in case was taken twice")
	}
}
