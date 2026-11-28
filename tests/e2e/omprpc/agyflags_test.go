package omprpc_test

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

var agyHelpFlag = regexp.MustCompile(`(?m)^\s+(-[\w-]+|--[\w-]+)\b`)

func realAgy(t *testing.T) string {
	t.Helper()
	cagehost.SkipInside(t, "the installed agy lives in the user's home, which a cage empties")
	path, err := exec.LookPath("agy")
	if err != nil {
		t.Skip("agy is not installed")
	}
	return path
}

func TestEveryFlagTheFactoryPassesToAgyIsListedInAgyHelp(t *testing.T) {
	t.Parallel()
	agy := realAgy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, agy, "-h")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("agy -h: %v\n%s", err, out.String())
	}

	flags := map[string]bool{}
	for _, m := range agyHelpFlag.FindAllStringSubmatch(out.String(), -1) {
		flags[m[1]] = true
	}
	if len(flags) < 10 {
		t.Fatalf("parsed only %d flags from `agy -h`:\n%s", len(flags), out.String())
	}

	argv := agyrpc.Argv(nil, agyrpc.Options{Model: "gemini-4-carbon-medium", Thinking: "medium", SchemaPath: "/tmp/s.json"})
	for _, arg := range argv {
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, _, _ := strings.Cut(arg, "=")
		if !flags[name] {
			t.Errorf("the factory passes %s (%s), which `agy -h` does not list", arg, name)
		}
	}
}
