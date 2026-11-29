package project_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestDetectStacksAndRepositoryValidation(t *testing.T) {
	t.Parallel()
	t.Run("node bun vitest typescript", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bun.lock"), []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{
			"name": "web-app",
			"scripts": {"build": "vite build", "lint": "eslint .", "typecheck": "tsc --noEmit", "test": "vitest run"},
			"dependencies": {"react": "^19.0.0"},
			"devDependencies": {"typescript": "^5.8.0", "vitest": "^3.0.0"}
		}`), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := project.Detect(dir, "shop", "acme/shop", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Repository != "acme/shop" || p.CageImage != "oven/bun:1" || !strings.Contains(p.Stack, "React") || !strings.Contains(p.Stack, "TypeScript") {
			t.Fatalf("unexpected detected project: %+v", p)
		}
		if !slices.Equal(p.Commands.Install, []string{"bun", "install", "--frozen-lockfile"}) ||
			!slices.Equal(p.Commands.UnitFiles, []string{"bunx", "vitest", "run", "{files}"}) {
			t.Fatalf("unexpected commands: %+v", p.Commands)
		}
		if p.Branches.Main != "main" || p.Branches.Staging != "staging" {
			t.Fatalf("unexpected branches: %+v", p.Branches)
		}
	})

	t.Run("effect and cloudflare workers stacks", func(t *testing.T) {
		t.Parallel()

		standaloneDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(standaloneDir, "tsconfig.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(standaloneDir, "package.json"), []byte(`{
			"name": "effect-svc",
			"dependencies": {"effect": "^3.14.0", "@effect/platform": "^0.80.0"}
		}`), 0o644); err != nil {
			t.Fatal(err)
		}
		standalone, err := project.Detect(standaloneDir, "effect-svc", "acme/effect-svc", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if standalone.Stack != "Effect / TypeScript" {
			t.Fatalf("standalone Stack = %q, want %q", standalone.Stack, "Effect / TypeScript")
		}

		reactEffectDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(reactEffectDir, "bun.lock"), []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(reactEffectDir, "package.json"), []byte(`{
			"name": "react-effect-app",
			"dependencies": {"react": "^19.0.0", "effect": "^3.14.0"},
			"devDependencies": {"typescript": "^5.8.0", "@effect/vitest": "^0.20.0"}
		}`), 0o644); err != nil {
			t.Fatal(err)
		}
		reactEffect, err := project.Detect(reactEffectDir, "react-effect", "acme/react-effect", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if reactEffect.Stack != "React / Effect / TypeScript" {
			t.Fatalf("reactEffect Stack = %q, want %q", reactEffect.Stack, "React / Effect / TypeScript")
		}
		if !slices.Equal(reactEffect.Commands.UnitFiles, []string{"bunx", "vitest", "run", "{files}"}) {
			t.Fatalf("reactEffect UnitFiles = %v, want [bunx vitest run {files}]", reactEffect.Commands.UnitFiles)
		}

		workersDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(workersDir, "wrangler.jsonc"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(workersDir, "tsconfig.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(workersDir, "package.json"), []byte(`{
			"name": "effect-worker",
			"dependencies": {"effect": "^3.14.0"}
		}`), 0o644); err != nil {
			t.Fatal(err)
		}
		workers, err := project.Detect(workersDir, "effect-worker", "acme/effect-worker", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if workers.Stack != "Effect / Cloudflare Workers / TypeScript" {
			t.Fatalf("workers Stack = %q, want %q", workers.Stack, "Effect / Cloudflare Workers / TypeScript")
		}

		atEffectDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(atEffectDir, "tsconfig.json"), []byte("{}"), 0o644)
		_ = os.WriteFile(filepath.Join(atEffectDir, "package.json"), []byte(`{
			"name": "platform-only",
			"dependencies": {"@effect/platform": "^0.80.0"}
		}`), 0o644)
		atEffect, err := project.Detect(atEffectDir, "platform-only", "acme/platform-only", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if atEffect.Stack != "Effect / TypeScript" {
			t.Fatalf("atEffect Stack = %q, want %q", atEffect.Stack, "Effect / TypeScript")
		}

		wranglerDepDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(wranglerDepDir, "tsconfig.json"), []byte("{}"), 0o644)
		_ = os.WriteFile(filepath.Join(wranglerDepDir, "package.json"), []byte(`{
			"name": "worker-pkg",
			"devDependencies": {"wrangler": "^4.0.0"}
		}`), 0o644)
		wranglerDep, err := project.Detect(wranglerDepDir, "worker-pkg", "acme/worker-pkg", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if wranglerDep.Stack != "Cloudflare Workers / TypeScript" {
			t.Fatalf("wranglerDep Stack = %q, want %q", wranglerDep.Stack, "Cloudflare Workers / TypeScript")
		}

		npmEffectTestDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(npmEffectTestDir, "tsconfig.json"), []byte("{}"), 0o644)
		_ = os.WriteFile(filepath.Join(npmEffectTestDir, "package.json"), []byte(`{
			"name": "npm-effect",
			"dependencies": {"effect": "^3.14.0"},
			"devDependencies": {"@effect/vitest": "^0.20.0"}
		}`), 0o644)
		npmEffectTest, err := project.Detect(npmEffectTestDir, "npm-effect", "acme/npm-effect", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(npmEffectTest.Commands.UnitFiles, []string{"npx", "vitest", "run", "{files}"}) {
			t.Fatalf("npmEffectTest UnitFiles = %v, want [npx vitest run {files}]", npmEffectTest.Commands.UnitFiles)
		}
	})

	t.Run("go module", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.24\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := project.Detect(dir, "go-api", "acme/go-api", "master", "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Stack != "Go" || p.Branches.Main != "master" || p.Branches.Staging != "staging" || !slices.Equal(p.Commands.Unit, []string{"go", "test", "./..."}) {
			t.Fatalf("unexpected go project: %+v", p)
		}
	})

	t.Run("python, rust, and unsupported stack error", func(t *testing.T) {
		t.Parallel()
		pyDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(pyDir, "requirements.txt"), []byte("pytest\n"), 0o644)
		py, err := project.Detect(pyDir, "py-svc", "acme/py-svc", "staging", "")
		if err != nil {
			t.Fatal(err)
		}
		if py.Stack != "Python" || py.Branches.Staging != "t12-staging" {
			t.Fatalf("unexpected python project: %+v", py)
		}

		rsDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(rsDir, "Cargo.toml"), []byte("[package]\nname='x'\n"), 0o644)
		rs, err := project.Detect(rsDir, "rs-svc", "acme/rs-svc", "main", "")
		if err != nil {
			t.Fatal(err)
		}
		if rs.Stack != "Rust" {
			t.Fatalf("unexpected rust project: %+v", rs)
		}

		genDir := t.TempDir()
		_, err = project.Detect(genDir, "plain-repo", "acme/plain", "main", "")
		if err == nil || !strings.Contains(err.Error(), project.ConfigPath) {
			t.Fatalf("expected unsupported stack error naming %s, got: %v", project.ConfigPath, err)
		}
		if strings.Contains(err.Error(), genDir) {
			t.Fatalf("error leaked temp path %q: %v", genDir, err)
		}
	})

	t.Run("repository schema rejects malformed slugs", func(t *testing.T) {
		t.Parallel()
		mustProblem(t, replace(t, validProject, `"stack":`, `"repository": "https://github.com/acme/shop", "stack":`), nil, "repository: must be a GitHub repository slug")
		mustProblem(t, replace(t, validProject, `"stack":`, `"repository": "../bad", "stack":`), nil, "repository: must be a GitHub repository slug")
		cfg := mustParse(t, replace(t, validProject, `"stack":`, `"repository": "acme/shop", "stack":`), nil)
		if cfg.Project.Repository != "acme/shop" {
			t.Fatalf("repository lost: %+v", cfg.Project)
		}
	})
}

func TestSlugForRepoHandlesCollisionsAndReservedNames(t *testing.T) {
	t.Parallel()
	existing := map[string]string{
		"shop":     "other/shop",
		"acme-app": "someone/acme-app",
	}
	if got := project.SlugForRepo("acme", "home", existing, record.ReservedProjectNames); got != "acme-home" {
		t.Fatalf("reserved slug gave %q, want acme-home", got)
	}
	if got := project.SlugForRepo("acme", "shop", existing, record.ReservedProjectNames); got != "acme-shop" {
		t.Fatalf("colliding slug gave %q, want acme-shop", got)
	}
	if got := project.SlugForRepo("other", "shop", existing, record.ReservedProjectNames); got != "shop" {
		t.Fatalf("same repo slug gave %q, want shop", got)
	}
	if got := project.SlugForRepo("acme", "a", existing, record.ReservedProjectNames); len(got) < 2 {
		t.Fatalf("short repo name gave %q", got)
	}
}

func TestDetectHardensSymlinksAndHonestStackCommands(t *testing.T) {
	t.Parallel()
	secret := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(secret, []byte(`{"name":"leaked"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	symDir := t.TempDir()
	if err := os.Symlink(secret, filepath.Join(symDir, "package.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := project.Detect(symDir, "sym", "acme/sym", "main", ""); err == nil || !strings.Contains(err.Error(), project.ConfigPath) {
		t.Fatalf("expected symlinked package.json to be ignored and rejected as unsupported stack, got: %v", err)
	} else if strings.Contains(err.Error(), symDir) {
		t.Fatalf("error leaked temp path %q: %v", symDir, err)
	}

	goDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module example.com/m\n\ngo 1.24\n"), 0o644)
	goProd, err := project.Detect(goDir, "go-svc", "acme/go-svc", "main", "")
	if err != nil {
		t.Fatal(err)
	}
	if goProd.CageImage != "golang:1.24-bookworm" || !slices.Equal(goProd.Commands.Typecheck, []string{"go", "test", "-run=^$", "./..."}) {
		t.Fatalf("unexpected go profile: %+v", goProd)
	}

	rsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(rsDir, "Cargo.toml"), []byte("[package]\nname='x'\n"), 0o644)
	rsProd, err := project.Detect(rsDir, "rs-svc", "acme/rs-svc", "main", "")
	if err != nil {
		t.Fatal(err)
	}
	if rsProd.CageImage != "rust:1-bookworm" {
		t.Fatalf("expected rust CageImage, got %q", rsProd.CageImage)
	}

	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@example.com"},
		{"commit", "--allow-empty", "-q", "-m", "main"},
		{"checkout", "-q", "-b", "t12-staging"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	prod := goProd
	prod.Branches = project.Branches{Main: "main", Staging: "t12-staging"}
	if err := project.Write(repo, prod, project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "-f", ".t12/config.json", ".t12/preferences.json"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "add t12 config"},
		{"checkout", "-q", "main"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if probs := project.Check(repo); len(probs) != 0 {
		t.Fatalf("Check on adopted repo without working-tree .t12 failed: %v", probs)
	}
	if _, err := project.Explain(repo); err != nil {
		t.Fatalf("Explain on adopted repo without working-tree .t12 failed: %v", err)
	}
	if got := project.StagingBranchOf(repo); got != "t12-staging" {
		t.Fatalf("StagingBranchOf = %q, want t12-staging", got)
	}
	if name, err := project.NameAt(repo); err != nil || name != prod.Name {
		t.Fatalf("NameAt = %q, %v", name, err)
	}

	symT12Repo := t.TempDir()
	extDir := t.TempDir()
	if err := os.Symlink(extDir, filepath.Join(symT12Repo, ".t12")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := project.Load(symT12Repo); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlinked .t12 Load error, got: %v", err)
	}
	if err := project.Write(symT12Repo, goProd, project.DefaultPreferences()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlinked .t12 Write error, got: %v", err)
	}
}

func TestStackTagsAndValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		stack string
		want  map[string]bool
	}{
		{
			name:  "catalogue prose",
			stack: "React with Optics components (Base UI) and Tailwind CSS, built by Vite; a Hono API on Cloudflare Workers, posts in D1, TypeScript strict, Vitest",
			want:  map[string]bool{project.StackTagCloudflareWorkers: true, project.StackTagTypeScript: true},
		},
		{
			name:  "effect cloudflare workers typescript",
			stack: "Effect / Cloudflare Workers / TypeScript",
			want:  map[string]bool{project.StackTagEffect: true, project.StackTagCloudflareWorkers: true, project.StackTagTypeScript: true},
		},
		{
			name:  "word boundaries prevent collisions",
			stack: "Web Workers / Service Workers / motion effects / Effective Go / side-effect",
			want:  map[string]bool{project.StackTagGo: true},
		},
		{
			name:  "substring collisions ignored",
			stack: "Django / MongoDB / Hugo / Celery Workers",
			want:  map[string]bool{},
		},
		{
			name:  "plain js nodejs stack",
			stack: "Express / Node.js",
			want:  map[string]bool{project.StackTagNodeJS: true},
		},
		{
			name:  "javascript and nodejs tokens",
			stack: "React / JavaScript / NodeJS",
			want:  map[string]bool{project.StackTagJavaScript: true, project.StackTagNodeJS: true},
		},
		{
			name:  "node without js does not match nodejs",
			stack: "DOM node / Next.js",
			want:  map[string]bool{},
		},
		{
			name:  "empty stack",
			stack: "   ",
			want:  map[string]bool{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := project.StackTags(tc.stack)
			if !maps.Equal(got, tc.want) {
				t.Fatalf("StackTags(%q) = %v, want %v", tc.stack, got, tc.want)
			}
		})
	}

	t.Run("worktree fallback detects workers and effect on pre-pr stacks", func(t *testing.T) {
		t.Parallel()
		workersDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(workersDir, "wrangler.toml"), []byte("name = 'x'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := project.StackTagsIn("Hono / TypeScript", workersDir)
		want := map[string]bool{project.StackTagTypeScript: true, project.StackTagCloudflareWorkers: true}
		if !maps.Equal(got, want) {
			t.Fatalf("StackTagsIn(wrangler.toml) = %v, want %v", got, want)
		}

		effectDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(effectDir, "package.json"), []byte(`{"dependencies":{"@effect/platform":"^0.80.0"},"devDependencies":{"@cloudflare/workers-types":"^4.0.0"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		got = project.StackTagsIn("Hono / Node.js", effectDir)
		want = map[string]bool{project.StackTagNodeJS: true, project.StackTagEffect: true, project.StackTagCloudflareWorkers: true}
		if !maps.Equal(got, want) {
			t.Fatalf("StackTagsIn(package.json) = %v, want %v", got, want)
		}

		symDir := t.TempDir()
		extWrangler := filepath.Join(t.TempDir(), "wrangler.toml")
		if err := os.WriteFile(extWrangler, []byte("name = 'x'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(extWrangler, filepath.Join(symDir, "wrangler.toml")); err != nil {
			t.Fatal(err)
		}
		got = project.StackTagsIn("Hono / TypeScript", symDir)
		want = map[string]bool{project.StackTagTypeScript: true}
		if !maps.Equal(got, want) {
			t.Fatalf("StackTagsIn(symlinked wrangler) = %v, want %v", got, want)
		}
	})

	for _, valid := range []string{
		project.StackTagTypeScript, project.StackTagJavaScript, project.StackTagNodeJS,
		project.StackTagEffect, project.StackTagCloudflareWorkers,
		project.StackTagGo, project.StackTagPython, project.StackTagRust,
	} {
		if !project.ValidStackTag(valid) {
			t.Errorf("ValidStackTag(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{"", "workers", "typescritp", "web-workers"} {
		if project.ValidStackTag(invalid) {
			t.Errorf("ValidStackTag(%q) = true, want false", invalid)
		}
	}
}
