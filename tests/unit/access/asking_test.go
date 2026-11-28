package access_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func ask(t *testing.T, s access.Store, email string) (string, access.Asking) {
	t.Helper()
	id, signedIn, err := s.AskAccess(email, access.AskOptions{})
	if err != nil || signedIn || id == "" {
		t.Fatalf("ask %s: signed in %v, %v", email, signedIn, err)
	}
	a, ok, err := s.Asked(id)
	if err != nil || !ok || a.Email != access.Normalize(email) || len(a.Code) != 6 {
		t.Fatalf("asked %s: %+v %v %v", email, a, ok, err)
	}
	return id, a
}

func TestAnApprovedAskBecomesASessionAndADeniedOneIsGone(t *testing.T) {
	t.Parallel()
	s, lan, _ := twoOperators(t)
	id, a := ask(t, s, " Hoa@Example.com ")
	if _, ok, _ := s.User(id); ok {
		t.Fatal("a waiting session is signed in")
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if w := s.Waiting(st); len(w) != 1 || w[0] != a {
		t.Fatalf("the Operator sees %+v, want %+v", w, a)
	}
	if err := s.Approve(lan, a.Email, "000000"); !errors.Is(err, access.ErrAsked) {
		t.Fatalf("approve with the wrong code: %v", err)
	}
	if err := s.Approve(lan, a.Email, a.Code); err != nil {
		t.Fatal(err)
	}
	u, ok, err := s.User(id)
	if err != nil || !ok || u.Email != "hoa@example.com" || u.Operator {
		t.Fatalf("approved session: %+v %v %v", u, ok, err)
	}
	if _, waiting, _ := s.Asked(id); waiting {
		t.Fatal("the approved ask still waits")
	}

	other, b := ask(t, s, "kim@example.com")
	if err := s.Deny(lan, b.Email); err != nil {
		t.Fatal(err)
	}
	if _, waiting, _ := s.Asked(other); waiting {
		t.Fatal("the denied ask still waits")
	}
	if _, ok, _ := s.User(other); ok {
		t.Fatal("a denied ask signed in")
	}
}

func TestOnlyAnOperatorLetsSomeoneIn(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	id, a := ask(t, s, "hoa@example.com")
	if err := s.SetOperator(lan, minh.Email, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(minh, a.Email, a.Code); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("approve by a Member: %v", err)
	}
	if err := s.Deny(minh, a.Email); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("deny by a Member: %v", err)
	}
	if _, waiting, _ := s.Asked(id); !waiting {
		t.Fatal("a Member's attempt removed the ask")
	}
}

func TestAskingAgainReplacesTheEarlierAskAndTheListIsCapped(t *testing.T) {
	t.Parallel()
	s, lan, _ := twoOperators(t)
	first, a := ask(t, s, "hoa@example.com")
	second, _ := ask(t, s, "hoa@example.com")
	if _, waiting, _ := s.Asked(first); waiting {
		t.Fatal("the earlier ask still waits")
	}
	if err := s.Approve(lan, a.Email, a.Code); !errors.Is(err, access.ErrAsked) {
		t.Fatalf("approve with the replaced code: %v", err)
	}
	if _, waiting, _ := s.Asked(second); !waiting {
		t.Fatal("the new ask does not wait")
	}
	for i := 1; i < access.MaxAsking; i++ {
		ask(t, s, fmt.Sprintf("p%d@example.com", i))
	}
	if _, _, err := s.AskAccess("one-more@example.com", access.AskOptions{}); !errors.Is(err, access.ErrFull) {
		t.Fatalf("ask past the cap: %v", err)
	}
	ask(t, s, "hoa@example.com")
	if _, _, err := s.AskAccess("not an address", access.AskOptions{}); err == nil {
		t.Fatal("an invalid address was accepted")
	}
}

func TestAnAskExpires(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access"), Now: func() time.Time { return now }}
	id, _ := ask(t, s, "hoa@example.com")
	now = now.Add(access.AskTTL + time.Minute)
	if _, waiting, _ := s.Asked(id); waiting {
		t.Fatal("an expired ask still waits")
	}
	if _, _, err := s.AskAccess("kim@example.com", access.AskOptions{}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := st.Asking["hoa@example.com"]; kept {
		t.Fatal("the expired ask stays in the file")
	}
}

func TestTheFirstAskOnAFactoryWithoutOperatorMakesTheOperatorWhenAllowed(t *testing.T) {
	t.Parallel()
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access")}
	if id, signedIn, err := s.AskAccess("hoa@example.com", access.AskOptions{}); err != nil || signedIn {
		t.Fatalf("not allowed: signed in %v, %v", signedIn, err)
	} else if _, waiting, _ := s.Asked(id); !waiting {
		t.Fatal("not allowed: the ask does not wait")
	}
	id, signedIn, err := s.AskAccess("lan@example.com", access.AskOptions{FirstOperator: true})
	if err != nil || !signedIn {
		t.Fatalf("allowed: signed in %v, %v", signedIn, err)
	}
	u, ok, err := s.User(id)
	if err != nil || !ok || !u.Operator || u.Email != "lan@example.com" {
		t.Fatalf("first Operator: %+v %v %v", u, ok, err)
	}
	if id, signedIn, err := s.AskAccess("kim@example.com", access.AskOptions{FirstOperator: true}); err != nil || signedIn {
		t.Fatalf("second ask: signed in %v, %v", signedIn, err)
	} else if _, waiting, _ := s.Asked(id); !waiting {
		t.Fatal("the second ask does not wait")
	}
}

func TestTheOperatorSeesWhenAnAskIsForAnExistingAccount(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	if err := s.SetOperator(lan, minh.Email, false); err != nil {
		t.Fatal(err)
	}
	_, a := ask(t, s, "hoa@example.com")
	_, b := ask(t, s, minh.Email)
	_, c := ask(t, s, lan.Email)
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]bool{}
	for _, w := range s.Waiting(st) {
		got[w.Email] = [2]bool{w.Existing, w.Operator}
	}
	want := map[string][2]bool{a.Email: {false, false}, b.Email: {true, false}, c.Email: {true, true}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("existing/operator: %v, want %v", got, want)
	}
	if err := s.Approve(lan, b.Email, b.Code); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(lan, a.Email, a.Code); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(s.Dir, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var approvals []string
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		var e struct {
			Action, Email string
			Existing      bool
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Action == "approve-access" {
			approvals = append(approvals, fmt.Sprintf("%s:%v", e.Email, e.Existing))
		}
	}
	if want := []string{b.Email + ":true", a.Email + ":false"}; fmt.Sprint(approvals) != fmt.Sprint(want) {
		t.Fatalf("approve-access log: %v, want %v", approvals, want)
	}
}

func TestAnOperatorDeniesEveryoneWaitingAtOnce(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	for i := range access.MaxAsking {
		ask(t, s, fmt.Sprintf("p%d@example.com", i))
	}
	if err := s.SetOperator(lan, minh.Email, false); err != nil {
		t.Fatal(err)
	}
	if err := s.DenyAll(minh); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("deny all by a Member: %v", err)
	}
	if err := s.DenyAll(lan); err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if w := s.Waiting(st); len(w) != 0 {
		t.Fatalf("still waiting after deny all: %d", len(w))
	}
	ask(t, s, "hoa@example.com")
}
