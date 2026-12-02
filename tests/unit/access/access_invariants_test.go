package access_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func twoOperators(t *testing.T) (s access.Store, staleLan, minh access.User) {
	t.Helper()
	s = access.Open(dbtest.New(t))
	boot, err := s.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	sess, lan, err := s.Redeem(boot, "lan@example.com", "")
	if err != nil || sess == "" {
		t.Fatalf("bootstrap sign-in: %v", err)
	}
	link, err := s.Invite(lan, "bakery-blog", "minh@example.com", access.TeamDeveloper, access.InviteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, minh, err = s.Redeem(link, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOperator(lan, "minh@example.com", true); err != nil {
		t.Fatal(err)
	}
	minh.Operator = true
	return s, lan, minh
}

func TestADemotedOperatorsCopyOfTheirUserCannotChangeAccess(t *testing.T) {
	t.Parallel()
	s, staleLan, minh := twoOperators(t)
	if err := s.SetOperator(minh, "lan@example.com", false); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"set-operator": s.SetOperator(staleLan, "minh@example.com", false),
		"set-level":    s.SetLevel(staleLan, "bakery-blog", "minh@example.com", access.TeamPM),
		"transfer":     s.Transfer(staleLan, "minh@example.com"),
		"invite": func() error {
			_, err := s.Invite(staleLan, "bakery-blog", "x@example.com", access.TeamPM, access.InviteOptions{})
			return err
		}(),
	} {
		if !errors.Is(err, access.ErrDenied) {
			t.Errorf("%s by a demoted Operator's open page: %v, want ErrDenied", name, err)
		}
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.Teams["bakery-blog"]["minh@example.com"] != access.TeamDeveloper {
		t.Fatalf("the demoted Operator changed a team: %v", st.Teams)
	}
}

func TestAnUnreadableProjectOrRequestHidesOnlyItselfFromTheList(t *testing.T) {
	t.Parallel()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const (
		granted   = "r-20261122-100000-aaaa"
		moved     = "r-20261122-100000-bbbb"
		corrupt   = "r-20261122-100000-cccc"
		strangers = "r-20261122-100000-dddd"
	)
	repo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for id, c := range map[string]struct{ opener, repo string }{
		granted:   {"person:other@example.com", repo},
		moved:     {"person:minh@example.com", filepath.Join(t.TempDir(), "gone")},
		corrupt:   {"person:minh@example.com", repo},
		strangers: {"person:other@example.com", ""},
	} {
		if _, err := h.Create(id, map[string]any{"opened_by": c.opener}); err != nil {
			t.Fatal(err)
		}
		if c.repo != "" {
			if _, err := h.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": c.repo}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	corruptEvents(t, h, corrupt)
	minh := access.User{Email: "minh@example.com"}
	st := access.State{Teams: map[string]map[string]string{"bakery-blog": {"minh@example.com": access.TeamPM}}}
	got, err := access.Visible(h, st, minh)
	if err != nil {
		t.Fatalf("one unreadable project or request took down the list: %v", err)
	}
	if got[granted] != "bakery-blog" {
		t.Errorf("the team's request is missing or unnamed: %v", got)
	}
	if name, ok := got[moved]; !ok || name != "" {
		t.Errorf("a request whose project folder moved must stay listed for its opener, nameless: %v", got)
	}
	if _, ok := got[corrupt]; ok {
		t.Errorf("a request whose record cannot be read is shown to someone with no grant: %v", got)
	}
	if _, ok := got[strangers]; ok {
		t.Errorf("another person's request with no project is shown: %v", got)
	}
}

func TestVisibleWithWarningsReportsCorruptProjectAndSkipsMisclassification(t *testing.T) {
	t.Parallel()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const (
		validReq       = "r-20261122-100000-aaaa"
		movedReq       = "r-20261122-100000-bbbb"
		corruptProdReq = "r-20261122-100000-cccc"
		corruptEvReq   = "r-20261122-100000-dddd"
	)
	validRepo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(validRepo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(validRepo, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	corruptRepo := filepath.Join(t.TempDir(), "broken")
	if err := os.MkdirAll(filepath.Join(corruptRepo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptRepo, ".t12", "config.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	for id, c := range map[string]struct{ opener, repo string }{
		validReq:       {"person:other@example.com", validRepo},
		movedReq:       {"person:minh@example.com", filepath.Join(t.TempDir(), "gone")},
		corruptProdReq: {"person:minh@example.com", corruptRepo},
		corruptEvReq:   {"person:minh@example.com", ""},
	} {
		if _, err := h.Create(id, map[string]any{"opened_by": c.opener}); err != nil {
			t.Fatal(err)
		}
		if c.repo != "" {
			if _, err := h.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": c.repo}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	corruptEvents(t, h, corruptEvReq)

	minh := access.User{Email: "minh@example.com"}
	st := access.State{Teams: map[string]map[string]string{"bakery-blog": {"minh@example.com": access.TeamPM}}}
	got, warnings, err := access.VisibleWithWarnings(h, st, minh)
	if err != nil {
		t.Fatalf("VisibleWithWarnings failed: %v", err)
	}
	if got[validReq] != "bakery-blog" {
		t.Errorf("valid request missing or wrong project: %v", got)
	}
	if name, ok := got[movedReq]; !ok || name != "" {
		t.Errorf("moved project request must remain visible to opener as nameless: %v", got)
	}
	if _, ok := got[corruptProdReq]; ok {
		t.Errorf("corrupt project request was misclassified into visible list: %v", got)
	}
	if _, ok := got[corruptEvReq]; ok {
		t.Errorf("corrupt events request should not be visible: %v", got)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings count = %d (%v), want 2", len(warnings), warnings)
	}
	var msgs []string
	for _, w := range warnings {
		msgs = append(msgs, w.Error())
	}
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, corruptProdReq) || !strings.Contains(joined, corruptEvReq) {
		t.Errorf("warnings %q missing expected request IDs", joined)
	}
	if strings.Contains(joined, movedReq) {
		t.Errorf("moved project (ErrNotExist) should not warn: %q", joined)
	}

	gotOp, opWarnings, err := access.VisibleWithWarnings(h, st, access.User{Email: "op@example.com", Operator: true})
	if err != nil {
		t.Fatalf("VisibleWithWarnings for operator failed: %v", err)
	}
	if name, ok := gotOp[corruptProdReq]; !ok || name != "" {
		t.Errorf("corrupt project request missing or non-empty for operator: %v", gotOp)
	}
	if name, ok := gotOp[corruptEvReq]; !ok || name != "" {
		t.Errorf("corrupt events request missing or non-empty for operator: %v", gotOp)
	}
	if len(opWarnings) != 2 {
		t.Fatalf("operator warnings count = %d (%v), want 2", len(opWarnings), opWarnings)
	}
}

func TestStoreUpdateWritesTheAuditLogWithTheChange(t *testing.T) {
	t.Parallel()
	s := access.Open(dbtest.New(t))
	if _, err := s.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ReadLog()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0]["action"] != "bootstrap-link" || entries[0]["by"] != "shell" {
		t.Fatalf("audit log after Bootstrap = %v, want one bootstrap-link entry", entries)
	}
}

// corruptEvents appends a row to a request's event stream that is not a valid event line.
func corruptEvents(t *testing.T, h record.Home, id string) {
	t.Helper()
	_, err := h.DB.Exec(context.Background(),
		`INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, 1000, 'bad', 'bad', $2, '{}'::jsonb)`,
		"request:"+id, []byte("not json\n"))
	if err != nil {
		t.Fatal(err)
	}
}
