package mutate_test

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func info(id string, blocks, kills []string, keep bool) mutate.TestInfo {
	return mutate.TestInfo{ID: id, Blocks: blocks, Kills: kills, Keep: keep}
}

func TestATestWhoseBlocksAndKillsAreAllCoveredElsewhereIsACandidate(t *testing.T) {
	t.Parallel()
	got := mutate.PruneCandidates([]mutate.TestInfo{
		info("big", []string{"a", "b", "c"}, []string{"m1", "m2"}, false),
		info("small", []string{"a", "b"}, []string{"m1"}, false),
	})
	if !slices.Equal(got, []string{"small"}) {
		t.Errorf("got %v", got)
	}
}

func TestAUniqueBlockOrAUniqueKillKeepsTheTest(t *testing.T) {
	t.Parallel()
	got := mutate.PruneCandidates([]mutate.TestInfo{
		info("big", []string{"a", "b"}, []string{"m1"}, false),
		info("uniqueBlock", []string{"a", "z"}, nil, false),
		info("uniqueKill", []string{"a"}, []string{"m9"}, false),
	})
	if len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

func TestTwoIdenticalTestsListOnlyOne(t *testing.T) {
	t.Parallel()
	withKill := mutate.PruneCandidates([]mutate.TestInfo{
		info("twinB", []string{"a"}, []string{"m"}, false),
		info("twinA", []string{"a"}, []string{"m"}, false),
	})
	if !slices.Equal(withKill, []string{"twinA"}) {
		t.Errorf("twins that kill: got %v; deleting the list must leave one twin", withKill)
	}
	blocksOnly := mutate.PruneCandidates([]mutate.TestInfo{
		info("twinB", []string{"a"}, nil, false),
		info("twinA", []string{"a"}, nil, false),
	})
	if !slices.Equal(blocksOnly, []string{"twinA"}) {
		t.Errorf("twins that only cover: got %v; deleting the list must leave one twin", blocksOnly)
	}
	killsOnly := mutate.PruneCandidates([]mutate.TestInfo{
		info("twinB", []string{"a", "b"}, []string{"m"}, false),
		info("twinA", []string{"a", "c"}, []string{"m"}, false),
		info("other", []string{"a", "b", "c"}, nil, false),
	})
	if len(killsOnly) != 1 {
		t.Errorf("twins that share a kill but not a block: got %v, want exactly one (the other twin is the only one that kills m)", killsOnly)
	}
}

func TestProtectedAndSilentTestsAreNeverListedButStillCount(t *testing.T) {
	t.Parallel()
	got := mutate.PruneCandidates([]mutate.TestInfo{
		info("a-guard", []string{"a", "b"}, []string{"m"}, true),
		info("dup", []string{"a", "b"}, []string{"m"}, false),
		info("silent", nil, nil, false),
	})
	if !slices.Equal(got, []string{"dup"}) {
		t.Errorf("got %v", got)
	}
}

func TestRefusalWordsInANameOrAMessageProtectATest(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"TestStoreRefusesEscape", "TestRefusedPath", "TestRejectsBadHash", "TestDeniesWrite", "TestAccessDenied"} {
		if !mutate.IsRefusalTest(name, nil) {
			t.Errorf("%s not protected", name)
		}
	}
	if mutate.IsRefusalTest("TestRoundTrip", []string{"got 1, want 2"}) {
		t.Error("an ordinary test is protected")
	}
	if !mutate.IsRefusalTest("TestRoundTrip", []string{"got 1, want 2", "path was REFUSED"}) {
		t.Error("a refusal in the failure message must protect the test")
	}
}

const testFile = `package unit

import (
	"testing"

	"example.com/m/internal/other"
	st "example.com/m/internal/store"
	"example.com/m/internal/sandbox"
)

func TestUsesStore(t *testing.T)   { st.Canonical(nil) }
func TestUsesSandbox(t *testing.T) { _ = sandbox.Policy{} }
func TestUsesOther(t *testing.T)   { other.Do() }
func helper()                      { st.Canonical(nil) }
func TestNothing(t *testing.T)     {}
`

func TestSecurityTargetsAreTestsThatTouchASecurityPackage(t *testing.T) {
	t.Parallel()
	got, err := mutate.SecurityTargets("x_test.go", []byte(testFile), "example.com/m")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["TestUsesStore"] || !got["TestUsesSandbox"] {
		t.Errorf("got %v", got)
	}
}
