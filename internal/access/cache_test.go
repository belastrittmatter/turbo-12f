package access

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

// instance is a Store with its own cache and clock over a database shared with other instances, as two Vercel
// function instances are.
func instance(c *db.Client) (Store, *time.Time) {
	s := Open(c)
	clock := time.Now()
	s.cache.now = func() time.Time { return clock }
	return s, &clock
}

func TestAWarmInstanceReadsNothingWhileNothingChanged(t *testing.T) {
	c := dbtest.New(t)
	s, clock := instance(c)
	if _, err := s.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.User(id); err != nil || !ok {
		t.Fatalf("User: ok=%v err=%v", ok, err)
	}
	if _, err := s.Read(); err != nil {
		t.Fatal(err)
	}

	before := c.Calls()
	for range 20 {
		if _, ok, err := s.User(id); err != nil || !ok {
			t.Fatalf("User: ok=%v err=%v", ok, err)
		}
		if st, err := s.Read(); err != nil || !st.HasOperator() {
			t.Fatalf("Read: operator=%v err=%v", st.HasOperator(), err)
		}
	}
	if n := c.Calls() - before; n != 0 {
		t.Fatalf("40 reads inside %v cost %d database calls, want none", headFresh, n)
	}

	*clock = clock.Add(headFresh + time.Second)
	before = c.Calls()
	for range 20 {
		if _, ok, _ := s.User(id); !ok {
			t.Fatal("session lost")
		}
		if _, err := s.Read(); err != nil {
			t.Fatal(err)
		}
	}
	if n := c.Calls() - before; n != 1 {
		t.Fatalf("40 reads after the revision went stale cost %d database calls, want 1 (the revision)", n)
	}
}

func TestAChangeOnAnotherInstanceIsSeenWithinTheTTL(t *testing.T) {
	c := dbtest.New(t)
	a, clock := instance(c)
	b := Open(c)
	if _, err := a.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	op := userOf(t, a, "op@example.com")
	if _, _, err := a.ShareProjectWithOptions(op, "billing", "dev@example.com", Editor, InviteOptions{Password: "dev-pass-12345"}); err != nil {
		t.Fatal(err)
	}
	devID, _, err := a.SignInPassword("dev@example.com", "dev-pass-12345")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := a.User(devID); !ok {
		t.Fatal("dev cannot sign in")
	}
	if st, _ := a.Read(); st.Teams["billing"]["dev@example.com"] != Editor {
		t.Fatalf("level = %q, want editor", st.Teams["billing"]["dev@example.com"])
	}

	// Another instance lowers dev's level and then removes the account.
	if err := b.SetLevel(op, "billing", "dev@example.com", Viewer); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(headFresh + time.Second)
	if st, err := a.Read(); err != nil || st.Teams["billing"]["dev@example.com"] != Viewer {
		t.Fatalf("after %v the level is %q (err %v), want viewer", headFresh+time.Second, st.Teams["billing"]["dev@example.com"], err)
	}
	if err := b.DeleteAccount(userOf(t, b, "dev@example.com")); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(headFresh + time.Second)
	if _, ok, err := a.User(devID); err != nil || ok {
		t.Fatalf("a deleted account still signs in after %v: ok=%v err=%v", headFresh+time.Second, ok, err)
	}
	if st, _ := a.Read(); slicesContainsUser(st, "dev@example.com") {
		t.Fatal("a deleted account is still in the snapshot")
	}
}

func TestASignOutOnAnotherInstanceReachesThisOneWithinUserTTL(t *testing.T) {
	c := dbtest.New(t)
	a, clock := instance(c)
	b := Open(c)
	if _, err := a.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	id, _, err := a.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := a.User(id); !ok {
		t.Fatal("not signed in")
	}
	if err := b.SignOut(id); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(userTTL + time.Second)
	if _, ok, err := a.User(id); err != nil || ok {
		t.Fatalf("a session ended elsewhere still works after %v: ok=%v err=%v", userTTL, ok, err)
	}
}

func TestSigningOutOrChangingSomethingHereTakesEffectAtOnce(t *testing.T) {
	c := dbtest.New(t)
	s := Open(c)
	if _, err := s.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	op := userOf(t, s, "op@example.com")
	id, _, err := s.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{id, other} {
		if _, ok, _ := s.User(sid); !ok {
			t.Fatal("not signed in")
		}
	}
	if err := s.SignOut(id); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.User(id); ok {
		t.Fatal("a session signed out on this instance still works")
	}
	if err := s.SetHandle(op, "boss"); err != nil {
		t.Fatal(err)
	}
	if u, ok, _ := s.User(other); !ok || u.Handle != "boss" {
		t.Fatalf("a change made here is not seen at once: ok=%v handle=%q", ok, u.Handle)
	}
	if _, err := s.SignOutOthers(op, id); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.User(other); ok {
		t.Fatal("a session revoked on this instance still works")
	}
}

func TestAReadStateIsTheCallersToChange(t *testing.T) {
	c := dbtest.New(t)
	s := Open(c)
	if _, err := s.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Read()
	st.Users[0].Operator = false
	st.Teams["x"] = map[string]string{"y": Editor}
	again, _ := s.Read()
	if !again.HasOperator() || again.Teams["x"] != nil {
		t.Fatal("a caller changing the State it read changed what the next Read returns")
	}
}

func slicesContainsUser(st State, email string) bool {
	_, ok := st.user(email)
	return ok
}
