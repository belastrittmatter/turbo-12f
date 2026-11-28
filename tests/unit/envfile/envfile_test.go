package envfile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/envfile"
)

func TestTheEnvFileFillsUnsetKeysAndRefusesAReadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "env")
	text := "# factory credentials\nT12_TEST_A=one\nexport T12_TEST_B=\"two words\"\nT12_TEST_C='kept?'\n\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("T12_TEST_C", "from the shell")
	for _, k := range []string{"T12_TEST_A", "T12_TEST_B"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	if err := envfile.Load(path); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("T12_TEST_A") != "one" || os.Getenv("T12_TEST_B") != "two words" || os.Getenv("T12_TEST_C") != "from the shell" {
		t.Fatalf("A=%q B=%q C=%q", os.Getenv("T12_TEST_A"), os.Getenv("T12_TEST_B"), os.Getenv("T12_TEST_C"))
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := envfile.Load(path); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a readable credentials file: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(bad, []byte("not a pair\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := envfile.Load(bad); err == nil || !strings.Contains(err.Error(), ":1:") {
		t.Fatalf("a bad line: %v", err)
	}
	if err := envfile.Load(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("a missing file: %v", err)
	}
}

func TestEnvfileUpdateReadMapSyncAndMask(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "env")

	if err := envfile.Update(path, map[string]string{
		"GEMINI_API_KEY":   "AIza-test-1234",
		"QUOTED_NOTE":      "hello # world",
		"SINGLE_IN_DOUBLE": "it's ok",
	}, nil); err != nil {
		t.Fatalf("initial Update: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("env file mode = %o, want 0600", mode)
	}

	got, err := envfile.ReadMap(path)
	if err != nil {
		t.Fatalf("ReadMap: %v", err)
	}
	if got["GEMINI_API_KEY"] != "AIza-test-1234" || got["QUOTED_NOTE"] != "hello # world" || got["SINGLE_IN_DOUBLE"] != "it's ok" {
		t.Fatalf("unexpected ReadMap values: %+v", got)
	}

	if err := os.WriteFile(path, []byte("# comment stays\nT12_KEEP=stay\nexport T12_EDIT=\"old value\"\nT12_DROP=gone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := envfile.Update(path, map[string]string{
		"T12_EDIT": "new value",
		"T12_NEW":  "added",
	}, []string{"T12_DROP"}); err != nil {
		t.Fatalf("Update existing: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "# comment stays") || !strings.Contains(text, "T12_KEEP=stay") || strings.Contains(text, "T12_DROP") {
		t.Fatalf("unexpected updated envfile:\n%s", text)
	}
	got, err = envfile.ReadMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["T12_KEEP"] != "stay" || got["T12_EDIT"] != "new value" || got["T12_NEW"] != "added" {
		t.Fatalf("unexpected round-tripped map: %+v", got)
	}

	for _, bad := range []struct {
		key, val string
	}{
		{"BAD KEY", "x"},
		{"GOOD_KEY", "line1\nline2"},
		{"GOOD_KEY", `both "and" 'quotes'`},
	} {
		if err := envfile.Update(path, map[string]string{bad.key: bad.val}, nil); err == nil {
			t.Errorf("Update(%q=%q) unexpectedly succeeded", bad.key, bad.val)
		}
	}

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := envfile.Update(path, map[string]string{"T12_NEW": "x"}, nil); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("Update on 0644 file = %v, want chmod 600 refusal", err)
	}

	if err := envfile.SyncProcess(map[string]string{"T12_SYNC_TEST": "val"}, []string{"T12_SYNC_DROP"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Unsetenv("T12_SYNC_TEST") })
	if os.Getenv("T12_SYNC_TEST") != "val" {
		t.Fatalf("T12_SYNC_TEST = %q, want val", os.Getenv("T12_SYNC_TEST"))
	}

	if envfile.MaskSecret("") != "" || envfile.MaskSecret("short") != "••••" || envfile.MaskSecret("sk-ant-12345678") != "••••5678" {
		t.Fatalf("unexpected MaskSecret results")
	}
}
