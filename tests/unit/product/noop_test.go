package product_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestIsNoopCommandClassifiesDirectAndWrappedNoops(t *testing.T) {
	t.Parallel()
	noops := [][]string{
		{"true"},
		{"/bin/true"},
		{"/usr/bin/true"},
		{":"},
		{"env", "true"},
		{"/usr/bin/env", "CI=1", "FOO=bar", "true"},
		{"env", "-i", "CI=1", "--", "/bin/true"},
		{"env", "-u", "HOME", ":"},
		{"sh", "-c", "true"},
		{"sh", "-c", ""},
		{"sh", "-c", "   ; \n ; "},
		{"sh", "-c", ":"},
		{"sh", "-c", "exit 0"},
		{"bash", "-lc", "true; exit 0"},
		{"dash", "-ec", ": && /usr/bin/true || true"},
		{"zsh", "-c", "# no tests configured\ntrue\n"},
		{"/bin/sh", "-e", "-c", "true; :"},
		{"sh", "-c", "--", "true"},
		{"sh", "-c", "true;"},
		{"sh", "-c", "'true'; \"true\""},
		{"sh", "-c", "\"tr\\" + "\nue\""},
		{"env", "CI=1", "sh", "-lc", "'true'; \"exit\" \"0\""},
	}
	for _, argv := range noops {
		if !product.IsNoopCommand(argv) {
			t.Errorf("IsNoopCommand(%q) = false, want true", argv)
		}
		if got := product.CommandCoverage(argv); got != record.CoverageNoopTrue {
			t.Errorf("CommandCoverage(%q) = %q, want %q", argv, got, record.CoverageNoopTrue)
		}
	}
}

func TestIsNoopCommandRejectsRealWorkAndUnsupportedSyntax(t *testing.T) {
	t.Parallel()
	real := [][]string{
		nil,
		{},
		{"go", "test", "./..."},
		{"npm", "test"},
		{"pytest"},
		{"cargo", "test"},
		{"env"},
		{"env", "CI=1"},
		{"env", "-S", "true"},
		{"sh", "-c", "echo lint >> /tmp/marks/lint; true"},
		{"sh", "-c", "echo lint >> /tmp/marks/lint; true true"},
		{"sh", "-c", "echo ok; true"},
		{"sh", "-c", "true; echo ok"},
		{"sh", "-c", "echo 'true; true'"},
		{"sh", "-c", "true > /tmp/touched"},
		{"sh", "-c", ": > /tmp/touched"},
		{"sh", "-c", "echo no tests && exit 0"},
		{"sh", "-c", "exit 1"},
		{"sh", "-c", "true &&"},
		{"sh", "-c", "true &"},
		{"sh", "-c", "echo ok | true"},
		{"sh", "-c", "VAR=$(id); true"},
		{"sh", "-c", `echo "$HOME"; true`},
		{"sh", "--", "-c", "true"},
		{"sh", "script.sh"},
		{"sh", "-c", "'unclosed"},
		{"sh", "-c", `"tr\ue"`},
		{"sh", "-c", `"\:"`},
		{"sh", "-c", `"exit" "\0"`},
	}
	for _, argv := range real {
		if product.IsNoopCommand(argv) {
			t.Errorf("IsNoopCommand(%q) = true, want false", argv)
		}
	}
	if got := product.CommandCoverage(nil); got != record.CoverageSkipped {
		t.Errorf("CommandCoverage(nil) = %q, want %q", got, record.CoverageSkipped)
	}
	if got := product.CommandCoverage([]string{"go", "test", "./..."}); got != record.CoverageRan {
		t.Errorf("CommandCoverage(go test) = %q, want %q", got, record.CoverageRan)
	}
}
