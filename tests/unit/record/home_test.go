package record_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestDefaultHomeAndRoot(t *testing.T) {
	t.Setenv(record.HomeEnv, "")
	userHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	gotHome, err := record.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	wantHome := filepath.Join(userHome, "t12", "home")
	if gotHome != wantHome {
		t.Fatalf("DefaultHome() = %q, want %q", gotHome, wantHome)
	}
	gotRoot, err := record.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(userHome, "t12")
	if gotRoot != wantRoot {
		t.Fatalf("DefaultRoot() = %q, want %q", gotRoot, wantRoot)
	}

	custom := filepath.Join(t.TempDir(), "custom-home")
	t.Setenv(record.HomeEnv, custom)
	gotCustom, err := record.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	if gotCustom != custom {
		t.Fatalf("DefaultHome() with %s = %q, want %q", record.HomeEnv, gotCustom, custom)
	}

	t.Setenv(record.HomeEnv, "~/my-t12/home")
	gotTilde, err := record.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	wantTilde := filepath.Join(userHome, "my-t12", "home")
	if gotTilde != wantTilde {
		t.Fatalf("DefaultHome() with ~/ = %q, want %q", gotTilde, wantTilde)
	}

	gotProduct := record.ProductDir("/Users/alice/t12/home/", "bakery-blog")
	wantProduct := filepath.Join("/Users/alice/t12", "bakery-blog")
	if gotProduct != wantProduct {
		t.Fatalf("ProductDir() = %q, want %q", gotProduct, wantProduct)
	}

	t.Setenv("HOME", "")
	t.Setenv(record.HomeEnv, custom)
	gotNoHome, err := record.ResolveHome("")
	if err != nil || gotNoHome != custom {
		t.Fatalf("ResolveHome with empty HOME and absolute %s: got %q err=%v, want %q", record.HomeEnv, gotNoHome, err, custom)
	}

	t.Setenv("HOME", userHome)
	relDir := t.TempDir()
	t.Chdir(relDir)
	gotRel, err := record.ResolveHome("sub/home")
	if err != nil || gotRel != filepath.Join(relDir, "sub", "home") {
		t.Fatalf("ResolveHome relative = %q err=%v, want %q", gotRel, err, filepath.Join(relDir, "sub", "home"))
	}

	gotExplicitTilde, err := record.ResolveHome("~/explicit/home")
	if err != nil || gotExplicitTilde != filepath.Join(userHome, "explicit", "home") {
		t.Fatalf("ResolveHome explicit tilde = %q err=%v", gotExplicitTilde, err)
	}
}
