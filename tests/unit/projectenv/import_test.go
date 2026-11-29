package projectenv_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// oldHome writes project-env/bakery.json the way the file store did, sealed under key.
func oldHome(t *testing.T, key []byte, value string) string {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	sealed := g.Seal(nil, nonce, []byte(value), []byte("bakery\x00STRIPE_KEY"))
	file := map[string]any{"project": "bakery", "vars": []map[string]any{{
		"name": "STRIPE_KEY", "environments": []string{"production"},
		"nonce": base64.StdEncoding.EncodeToString(nonce), "cipher": base64.StdEncoding.EncodeToString(sealed),
		"updated_at": "2026-01-02T03:04:05Z", "updated_by": "ada@example.com",
	}}}
	raw, _ := json.Marshal(file)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "project-env"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "project-env", "bakery.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestImportCarriesOldCiphertextsOverWhenTheKeyIsTheOldKey(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	home := oldHome(t, key, "live-secret-value")
	h := recordtest.New(t)
	t.Setenv(projectenv.KeyEnv, base64.StdEncoding.EncodeToString(key))

	for range 2 { // idempotent
		rep, err := importer.Run(context.Background(), h.DB, home, importer.Options{Only: []string{"projectenv"}})
		if err != nil || rep.Failed() {
			t.Fatalf("import: %v %+v", err, rep)
		}
	}
	got, err := projectenv.Open(h).Resolve("bakery", projectenv.Production)
	if err != nil || got["STRIPE_KEY"] != "live-secret-value" {
		t.Fatalf("resolve = %v, %v", got, err)
	}
	entries, _ := projectenv.Open(h).List("bakery")
	if len(entries) != 1 || entries[0].UpdatedBy != "ada@example.com" || entries[0].UpdatedAt != "2026-01-02T03:04:05Z" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestImportRefusesAKeyThatDoesNotOpenTheOldVariablesAndWritesNothing(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	home := oldHome(t, key, "live-secret-value")
	h := recordtest.New(t)

	for name, set := range map[string]string{"no key": "", "wrong key": projectenv.GenerateKey()} {
		t.Setenv(projectenv.KeyEnv, set)
		rep, err := importer.Run(context.Background(), h.DB, home, importer.Options{Only: []string{"projectenv"}})
		if err != nil || !rep.Failed() {
			t.Fatalf("%s: import = %v %+v, want a failed step", name, err, rep)
		}
		if msg := rep.Steps[0].Err.Error(); strings.Contains(msg, "live-secret") || !strings.Contains(msg, projectenv.KeyEnv) {
			t.Fatalf("%s: message %q", name, msg)
		}
		if entries, _ := projectenv.Open(h).WithKey(projectenv.GenerateKey()).List("bakery"); len(entries) != 0 {
			t.Fatalf("%s: rows were written: %+v", name, entries)
		}
	}
}
