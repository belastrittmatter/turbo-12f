package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestConversationAndLegacyRequestCLIAliases(t *testing.T) {
	t.Parallel()
	homeDir := filepath.Join(t.TempDir(), "home")
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	const convID = "r-20261126-100000-abcd"
	if _, err := h.Create(convID, map[string]any{"title": "Rename request to conversation"}); err != nil {
		t.Fatal(err)
	}

	runCLI := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Main(args, &stdout, &stderr, Deps{})
		return code, stdout.String(), stderr.String()
	}

	if code, out, errOut := runCLI("conversation", "list", "--home", homeDir); code != 0 || !strings.Contains(out, convID) {
		t.Fatalf("conversation list = %d, out=%q, err=%q", code, out, errOut)
	}

	codeConv, outConv, errConv := runCLI("conversation", "status", "--home", homeDir, "--conversation", convID)
	if codeConv != 0 {
		t.Fatalf("conversation status = %d, err=%q", codeConv, errConv)
	}
	codeReq, outReq, errReq := runCLI("request", "status", "--home", homeDir, "--request", convID)
	if codeReq != 0 || outReq != outConv {
		t.Fatalf("legacy request status = %d (err=%q)\ngot:  %q\nwant: %q", codeReq, errReq, outReq, outConv)
	}

	if code, out, errOut := runCLI("conversation", "verify", "--home", homeDir, "--conversation", convID); code != 0 || !strings.Contains(out, "conversation "+convID+": event chain and every blob verified") {
		t.Fatalf("conversation verify = %d, out=%q, err=%q", code, out, errOut)
	}

	if code, _, errOut := runCLI("conversation", "status", "--home", homeDir); code != 2 || !strings.Contains(errOut, "t12: --conversation is required") {
		t.Fatalf("missing conversation id = %d, err=%q", code, errOut)
	}
}
