import { describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, mkdirSync, readdirSync, readFileSync, realpathSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import guard, { askApproval, type AskClock, decide, type GuardPolicy, TIMED_OUT } from "./guard";

const cwd = realpathSync(mkdtempSync(join(tmpdir(), "t12-guard-")));
mkdirSync(join(cwd, "src"));
mkdirSync(join(cwd, "docs"));
writeFileSync(join(cwd, "src", "a.ts"), "");

const blocked = (p: GuardPolicy | null, tool: string, input: Record<string, unknown>) =>
	decide(p, tool, input, cwd).block;

const hiddenPolicy: GuardPolicy = { hidden: ["tests/**", "**/*.test.ts"], bash: "allow" };

describe("no policy", () => {
	test("allows everything", () => {
		for (const [tool, input] of [
			["read", { path: "tests/a.ts" }],
			["write", { path: "/etc/passwd", content: "x" }],
			["bash", { command: "rm -rf /" }],
			["eval", { language: "py", code: "1" }],
			["grep", { pattern: "x" }],
		] as const) {
			expect(blocked(null, tool, input)).toBe(false);
			expect(blocked(undefined, tool, input)).toBe(false);
		}
	});

	test("empty policy object allows paths and bash", () => {
		expect(blocked({}, "write", { path: "src/a.ts", content: "" })).toBe(false);
		expect(blocked({}, "bash", { command: "ls" })).toBe(false);
	});
});

describe("hidden", () => {
	test("read/write/edit of hidden paths are blocked, others allowed", () => {
		expect(blocked(hiddenPolicy, "read", { path: "tests/unit/a.go" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "src/a.test.ts" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "tests/unit/a.go:10-20" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "./tests/x" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: join(cwd, "tests/x") })).toBe(true);
		expect(blocked(hiddenPolicy, "write", { path: "tests/new.go", content: "" })).toBe(true);
		expect(blocked(hiddenPolicy, "write", { path: "src/b.test.ts", content: "" })).toBe(true);
		expect(blocked(hiddenPolicy, "edit", { path: "tests/a.go" })).toBe(true);
		expect(blocked(hiddenPolicy, "edit", { input: "[src/x.test.ts#1A2B]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "src/a.ts" })).toBe(false);
		expect(blocked(hiddenPolicy, "write", { path: "src/a.ts", content: "" })).toBe(false);
		expect(blocked(hiddenPolicy, "edit", { input: "[src/a.ts#1A2B]\nPUT 1.=1:\n+x" })).toBe(false);
	});

	test("path lists and wrapper forms cannot smuggle hidden paths", () => {
		expect(blocked(hiddenPolicy, "read", { path: "src/a.ts; tests/x.go" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "src/a.ts tests/x.go" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "[tests/x.go#AB12]" })).toBe(true);
		expect(blocked(hiddenPolicy, "read", { path: "src/../tests/x.go" })).toBe(true);
	});

	test("hidden path through a symlink is blocked", () => {
		mkdirSync(join(cwd, "tests-real"));
		symlinkSync(join(cwd, "tests-real"), join(cwd, "link-to-tests"));
		const p: GuardPolicy = { hidden: ["tests-real/**"] };
		expect(blocked(p, "read", { path: "link-to-tests/x" })).toBe(true);
	});

	test("grep/find/glob/ast_grep are blocked when hidden is non-empty", () => {
		for (const tool of ["grep", "find", "glob", "ast_grep", "ast-grep"]) {
			expect(blocked(hiddenPolicy, tool, { path: "src" })).toBe(true);
			expect(blocked({ hidden: [] }, tool, { path: "src" })).toBe(false);
		}
	});

	test("lsp reads honour hidden and workspace-wide queries are blocked", () => {
		expect(blocked(hiddenPolicy, "lsp", { action: "hover", file: "tests/a.go", line: 1 })).toBe(true);
		expect(blocked(hiddenPolicy, "lsp", { action: "symbols", file: "*", query: "x" })).toBe(true);
		expect(blocked(hiddenPolicy, "lsp", { action: "hover", file: "src/a.ts", line: 1 })).toBe(false);
	});

	test("xd:// dispatch is checked as the mounted tool", () => {
		expect(
			blocked(hiddenPolicy, "write", { path: "xd://ast_edit", content: JSON.stringify({ paths: ["tests/a.go"], ops: [] }) }),
		).toBe(true);
		expect(
			blocked({ bash: "deny" }, "write", { path: "xd://bash", content: JSON.stringify({ command: "ls" }) }),
		).toBe(true);
		expect(blocked({ bash: "deny" }, "write", { path: "xd://bash", content: "not json" })).toBe(true);
	});
});

describe("read_only and writable", () => {
	const ro: GuardPolicy = { read_only: ["eslint.config.*", ".t12/**"], bash: "allow" };

	test("read_only: writes blocked, reads allowed", () => {
		expect(blocked(ro, "write", { path: "eslint.config.js", content: "" })).toBe(true);
		expect(blocked(ro, "write", { path: ".t12/state.json", content: "" })).toBe(true);
		expect(blocked(ro, "edit", { input: "[eslint.config.mjs#0000]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked(ro, "edit", { input: "[src/a.ts#0000]\nMV eslint.config.js" })).toBe(true);
		expect(blocked(ro, "edit", { input: "*** Begin Patch\n*** Update File: .t12/x\n*** End Patch" })).toBe(true);
		expect(blocked(ro, "edit", { path: "src/a.ts", edits: [{ op: "update", rename: ".t12/y" }] })).toBe(true);
		expect(blocked(ro, "ast_edit", { paths: ["eslint.config.js"], ops: [{ pat: "a", out: "b" }] })).toBe(true);
		expect(blocked(ro, "ast_edit", { paths: ["src"], ops: [{ pat: "a", out: "b" }] })).toBe(true);
		expect(blocked(ro, "ast_edit", { paths: ["src/*.ts"], ops: [{ pat: "a", out: "b" }] })).toBe(true);
		expect(blocked(ro, "ast_edit", { paths: ["src/a.ts"], ops: [{ pat: "a", out: "b" }] })).toBe(false);
		expect(blocked(ro, "read", { path: "eslint.config.js" })).toBe(false);
		expect(blocked(ro, "read", { path: ".t12/state.json" })).toBe(false);
		expect(blocked(ro, "grep", { pattern: "x" })).toBe(false);
		expect(blocked(ro, "write", { path: "src/a.ts", content: "" })).toBe(false);
	});

	test("writable allowlist: writes only inside it, reads anywhere", () => {
		const w: GuardPolicy = { writable: ["src/**", "docs/*.md"] };
		expect(blocked(w, "write", { path: "src/a.ts", content: "" })).toBe(false);
		expect(blocked(w, "write", { path: "src/deep/b.ts", content: "" })).toBe(false);
		expect(blocked(w, "write", { path: "docs/x.md", content: "" })).toBe(false);
		expect(blocked(w, "write", { path: "README.md", content: "" })).toBe(true);
		expect(blocked(w, "write", { path: "docs/x.txt", content: "" })).toBe(true);
		expect(blocked(w, "edit", { input: "[README.md#0000]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked(w, "read", { path: "README.md" })).toBe(false);
	});

	test("writable null means anywhere inside cwd", () => {
		expect(blocked({ writable: null }, "write", { path: "anything/x.txt", content: "" })).toBe(false);
	});

	test("edit with no recognizable path fails closed only when restricted", () => {
		expect(blocked({ writable: ["src/**"] }, "edit", { input: "garbage" })).toBe(true);
		expect(blocked({}, "edit", { input: "garbage" })).toBe(false);
	});

	test("hashline TAG-less tool_call views carrying path/paths are honoured", () => {
		expect(blocked(ro, "edit", { path: "eslint.config.js", paths: ["src/a.ts"] })).toBe(true);
		expect(blocked(ro, "edit", { path: "src/a.ts", paths: ["eslint.config.js"] })).toBe(true);
	});
});

describe("escaping cwd", () => {
	test("writes outside cwd are blocked even with an empty policy object", () => {
		expect(blocked({}, "write", { path: "../outside.txt", content: "" })).toBe(true);
		expect(blocked({}, "write", { path: "/tmp/outside.txt", content: "" })).toBe(true);
		expect(blocked({}, "write", { path: "~/x", content: "" })).toBe(true);
		expect(blocked({}, "edit", { input: "[../x.ts#0000]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked({}, "ast_edit", { paths: ["../x.ts"], ops: [] })).toBe(true);
		expect(blocked({}, "write", { path: "src/../src/ok.ts", content: "" })).toBe(false);
	});

	test("write through a symlink that leaves cwd is blocked", () => {
		const outside = realpathSync(mkdtempSync(join(tmpdir(), "t12-guard-out-")));
		symlinkSync(outside, join(cwd, "escape"));
		expect(blocked({}, "write", { path: "escape/x.txt", content: "" })).toBe(true);
	});

	test("reads outside cwd stay allowed without confine", () => {
		expect(blocked({}, "read", { path: "../x" })).toBe(false);
		expect(blocked({}, "write", { path: "local://notes.md", content: "" })).toBe(false);
		expect(blocked({}, "write", { path: "ssh://host/x", content: "" })).toBe(true);
	});
});

describe("glob semantics (match internal/globs)", () => {
	test("* crosses /", () => {
		const p: GuardPolicy = { hidden: ["src/*.ts"] };
		expect(blocked(p, "read", { path: "src/a/b.ts" })).toBe(true);
		expect(blocked(p, "read", { path: "src/a.ts" })).toBe(true);
		expect(blocked(p, "read", { path: "src/a.go" })).toBe(false);
	});

	test("**/ matches any directory prefix including none", () => {
		const p: GuardPolicy = { hidden: ["**/*.test.ts"] };
		expect(blocked(p, "read", { path: "a.test.ts" })).toBe(true);
		expect(blocked(p, "read", { path: "x/y/a.test.ts" })).toBe(true);
		expect(blocked(p, "read", { path: "a.ts" })).toBe(false);
	});

	test("dir/** matches everything under dir", () => {
		const p: GuardPolicy = { hidden: ["tests/**"] };
		expect(blocked(p, "read", { path: "tests/a" })).toBe(true);
		expect(blocked(p, "read", { path: "tests/a/b/c.go" })).toBe(true);
		expect(blocked(p, "read", { path: "src/tests/a" })).toBe(false);
	});

	test("? and character classes", () => {
		const p: GuardPolicy = { hidden: ["f?.[ab]", "g[!0-9].x"] };
		expect(blocked(p, "read", { path: "f1.a" })).toBe(true);
		expect(blocked(p, "read", { path: "f1.c" })).toBe(false);
		expect(blocked(p, "read", { path: "gz.x" })).toBe(true);
		expect(blocked(p, "read", { path: "g5.x" })).toBe(false);
	});
});

describe("bash", () => {
	test("deny", () => {
		expect(blocked({ bash: "deny" }, "bash", { command: "ls" })).toBe(true);
	});

	test("allow", () => {
		expect(blocked({ bash: "allow" }, "bash", { command: "rm -rf build" })).toBe(false);
	});

	test("exact allowlist: only the listed command lines", () => {
		const p: GuardPolicy = { bash: ["npm run lint", "go test ./..."] };
		expect(blocked(p, "bash", { command: "npm run lint" })).toBe(false);
		expect(blocked(p, "bash", { command: "  go test ./... \n" })).toBe(false);
		expect(blocked(p, "bash", { command: "npm run lint && rm -rf ." })).toBe(true);
		expect(blocked(p, "bash", { command: "npm run lint; rm -rf ." })).toBe(true);
		expect(blocked(p, "bash", { command: "npm run lint\nrm -rf ." })).toBe(true);
		expect(blocked(p, "bash", { command: "npm run" })).toBe(true);
		expect(blocked(p, "bash", { command: "npm run lint --fix" })).toBe(true);
		expect(blocked(p, "bash", {})).toBe(true);
	});

	test("empty allowlist denies", () => {
		expect(blocked({ bash: [] }, "bash", { command: "ls" })).toBe(true);
	});

	test("reason says what to do", () => {
		const d = decide({ bash: "deny" }, "bash", { command: "ls" }, cwd);
		expect(d.reason).toContain("read/edit/write");
	});
});

describe("no_tests: the core runs the suite, not the worker", () => {
	const p: GuardPolicy = { bash: "allow", no_tests: true };
	const bash = (policy: GuardPolicy, command: string) => blocked(policy, "bash", { command });

	test("denies the test runners", () => {
		for (const command of [
			"go test",
			"go test ./...",
			"go -C factory test ./tests/unit/...",
			"go -C=factory test ./tests/unit/...",
			"/usr/local/go/bin/go test ./...",
			"go test -run '^$' ./...",
			"gotestsum ./...",
			"vitest",
			"vitest run src/a.test.ts",
			"./node_modules/.bin/vitest",
			"npx vitest",
			"npx -y vitest run",
			"bunx vitest",
			"vp test",
			"vp test run",
			"npm test",
			"npm run test",
			"npm run test:unit",
			"npm --prefix web test",
			"pnpm test",
			"pnpm -C web run test",
			"pnpm exec vitest",
			"yarn test",
			"yarn vitest",
			"yarn dlx vitest",
			"bun test",
			"bun test factory/adapters/omp/guard.test.ts",
			"bun run test",
		]) {
			expect(bash(p, command), command).toBe(true);
		}
	});

	test("sees through the usual wrappers", () => {
		for (const command of [
			"time go test ./...",
			"time -p go test ./...",
			"env GOFLAGS=-count=1 go test ./...",
			"env -i -u HOME X=1 go test ./...",
			"CI=1 go test ./...",
			"FOO=1 BAR=2 vitest",
			"nice -n 5 go test ./...",
			"timeout 60 go test ./...",
			"timeout -s KILL 60 bun test",
			"nohup go test ./... &",
			"cd factory && go test ./...",
			"cd factory; go test ./...",
			"ls || go test ./...",
			"go build ./... && go test ./...",
			"go vet ./... | go test ./...",
			"echo start\ngo test ./...",
			"go build ./...\\\n && go test ./...",
			"(cd factory && go test ./...)",
			"if go test ./...; then echo ok; fi",
			"echo $(go test ./...)",
			"echo `go test ./...`",
			'echo "$(go test ./...)"',
			"bash -c 'go test ./...'",
			'sh -c "cd factory && go test ./..."',
			"bash -lc 'time env X=1 go test ./...'",
			"sh -c \"bash -c 'go test'\"",
			"eval 'go test ./...'",
			"eval go test ./...",
			"time bash -c 'npm test'",
			'echo "$(echo hi)"; go test ./...',
			'echo "`echo hi`" && vitest',
			"echo $(go test ./...) done",
		]) {
			expect(bash(p, command), command).toBe(true);
		}
	});

	test("allows ordinary commands, builds and vet", () => {
		for (const command of [
			"git status",
			"git diff HEAD~1",
			"ls -la",
			"cat factory/go.mod",
			"go build ./...",
			"go -C factory build ./...",
			"go vet ./...",
			"go -C factory vet ./...",
			"go list ./...",
			"go version",
			"gofmt -l .",
			"time go build ./...",
			"cd factory && go build ./... && go vet ./...",
			"npm install",
			"npm run build",
			"npm run lint",
			"bun add vitest",
			"bun run build",
			"yarn build",
			"pnpm run typecheck",
			"grep -rn 'go test' docs",
			"git commit -m 'go test is the core job'",
			"echo 'vitest' > notes.txt",
			"echo go test",
			"echo \"go test ./...\"",
			"# go test ./...",
			"ls # go test",
			"cat testing.md",
			'echo "$(git status) go test"',
			'echo "`ls` vitest" && ls',
			"bash script.sh",
			"bash -c 'go build ./...'",
			"command -v go",
			"gotest ./...",
			"",
		]) {
			expect(bash(p, command), command).toBe(false);
		}
	});

	test("refuses the tiers' own commands, with extra arguments, and nothing else", () => {
		const tiers: GuardPolicy = {
			bash: "allow",
			no_tests: true,
			test_commands: [["pytest", "tests/unit"], ["make", "check"], ["./gradlew", "test"]],
		};
		for (const command of ["pytest tests/unit", "pytest tests/unit -x", "make check", "CI=1 make check -j4", "./gradlew test --offline", "time make check"]) {
			expect(bash(tiers, command), command).toBe(true);
		}
		for (const command of ["make", "make build", "pip list", "./gradlew build", "git status"]) {
			expect(bash(tiers, command), command).toBe(false);
		}
		expect(bash(p, "make check")).toBe(false);
	});

	test("applies through the xd://bash device, and beats an exact allowlist", () => {
		expect(blocked(p, "write", { path: "xd://bash", content: JSON.stringify({ command: "go test ./..." }) })).toBe(true);
		expect(blocked(p, "write", { path: "xd://bash", content: JSON.stringify({ command: "git status" }) })).toBe(false);
		expect(bash({ bash: ["go test ./..."], no_tests: true }, "go test ./...")).toBe(true);
		expect(bash({ bash: ["go test ./..."] }, "go test ./...")).toBe(false);
	});

	test("is off without no_tests, and ignores a value other than true", () => {
		expect(bash({ bash: "allow" }, "go test ./...")).toBe(false);
		expect(bash({ bash: "allow", test_commands: [["make", "check"]] }, "make check")).toBe(false);
		expect(bash({ bash: "allow", no_tests: "yes" as unknown as boolean }, "go test ./...")).toBe(false);
	});

	test("the reason says the core runs the tests", () => {
		const d = decide(p, "bash", { command: "go test ./..." }, cwd);
		expect(d.block).toBe(true);
		expect(d.reason).toContain("core");
		expect(d.reason).toContain("timed");
	});

	test("code tools stay blocked, they could run the suite", () => {
		for (const tool of ["eval", "debug", "ida", "browser", "computer"]) {
			expect(blocked(p, tool, { code: "1" })).toBe(true);
			expect(blocked({ bash: "allow" }, tool, { code: "1" })).toBe(false);
		}
		expect(blocked(p, "write", { path: "xd://eval", content: JSON.stringify({ code: "1" }) })).toBe(true);
	});
});

describe("eval and other code runners", () => {
	test("blocked unless bash is allow", () => {
		for (const tool of ["eval", "debug", "ida", "browser", "computer"]) {
			expect(blocked({ bash: "deny" }, tool, { code: "1" })).toBe(true);
			expect(blocked({ bash: ["ls"] }, tool, { code: "1" })).toBe(true);
			expect(blocked({ bash: "allow" }, tool, { code: "1" })).toBe(false);
		}
	});
});

describe("other tools", () => {
	test("unknown tools are denied unless in allowed_tools", () => {
		const p: GuardPolicy = { hidden: ["tests/**"], bash: "deny", writable: ["src/**"], confine: true };
		expect(blocked(p, "submit_result", { path: "tests/x", summary: "done" })).toBe(true);
		expect(decide(p, "submit_result", { path: "tests/x", summary: "done" }, cwd).reason).toContain("not in the allowlist");
		expect(blocked(p, "todo", { op: "view" })).toBe(true);

		const withHost: GuardPolicy = { ...p, allowed_tools: ["submit-result"] };
		expect(blocked(withHost, "submit_result", { path: "tests/x", summary: "done" })).toBe(false);
		expect(blocked(withHost, "submit-result", { path: "tests/x", summary: "done" })).toBe(false);
		expect(blocked(withHost, "todo", { op: "view" })).toBe(true);
		expect(blocked({ ...hiddenPolicy, allowed_tools: ["read", "bash"] }, "read", { path: "tests/a.ts" })).toBe(true);
	});

	test("tts output and image inputs are path checked", () => {
		expect(blocked({ read_only: ["out/**"] }, "tts", { text: "x", output_path: "out/a.mp3" })).toBe(true);
		expect(blocked(hiddenPolicy, "generate_image", { subject: "x", input: [{ path: "tests/a.png" }] })).toBe(true);
	});

	test("lsp refactors are blocked while protected paths exist", () => {
		const p: GuardPolicy = { read_only: ["eslint.config.*"] };
		expect(blocked(p, "lsp", { action: "rename", file: "src/a.ts", line: 1, symbol: "a", new_name: "b" })).toBe(true);
		expect(blocked(p, "lsp", { action: "references", file: "src/a.ts", line: 1, symbol: "a" })).toBe(false);
		expect(blocked({}, "lsp", { action: "rename", file: "src/a.ts", line: 1, symbol: "a", new_name: "b" })).toBe(false);
	});
});

describe("confine", () => {
	const c: GuardPolicy = { confine: true, bash: "allow" };

	test("outside cwd is blocked for every file-touching tool", () => {
		expect(blocked(c, "read", { path: "../x" })).toBe(true);
		expect(blocked(c, "read", { path: "/etc/passwd" })).toBe(true);
		expect(blocked(c, "grep", { pattern: "x", path: "/home" })).toBe(true);
		expect(blocked(c, "find", { query: "x", grep_keywords: [], path: ".." })).toBe(true);
		expect(blocked(c, "glob", { path: "../**/*.ts" })).toBe(true);
		expect(blocked(c, "ast_grep", { pat: "x", path: "src; /tmp" })).toBe(true);
		expect(blocked(c, "lsp", { action: "hover", file: "../x.ts", line: 1 })).toBe(true);
		expect(blocked(c, "write", { path: "../x", content: "" })).toBe(true);
		expect(blocked(c, "edit", { input: "[../x#0000]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked(c, "ast_edit", { paths: ["../x.ts"], ops: [] })).toBe(true);
	});

	test(".git at root or any segment is blocked", () => {
		expect(blocked(c, "read", { path: ".git/config" })).toBe(true);
		expect(blocked(c, "read", { path: ".git" })).toBe(true);
		expect(blocked(c, "read", { path: "sub/.git/HEAD" })).toBe(true);
		expect(blocked(c, "read", { path: "src/../.git/HEAD" })).toBe(true);
		expect(blocked(c, "read", { path: ".git/objects/ab/cdef:raw" })).toBe(true);
		expect(blocked(c, "grep", { pattern: "x", path: ".git" })).toBe(true);
		expect(blocked(c, "glob", { path: ".git/**" })).toBe(true);
		expect(blocked(c, "glob", { path: "**/.git/**" })).toBe(true);
		expect(blocked(c, "glob", { path: ".g*/config" })).toBe(true);
		expect(blocked(c, "ast_grep", { pat: "x", path: ".git" })).toBe(true);
		expect(blocked(c, "lsp", { action: "hover", file: ".git/x", line: 1 })).toBe(true);
		expect(blocked(c, "write", { path: ".git/hooks/pre-commit", content: "" })).toBe(true);
		expect(blocked(c, "edit", { input: "[.git/config#0000]\nPUT 1.=1:\n+x" })).toBe(true);
		expect(blocked(c, "ast_edit", { paths: [".git"], ops: [] })).toBe(true);
	});

	test("normal in-project paths and lookalikes pass", () => {
		expect(blocked(c, "read", { path: "src/a.ts" })).toBe(false);
		expect(blocked(c, "read", { path: ".gitignore" })).toBe(false);
		expect(blocked(c, "read", { path: ".github/workflows/ci.yml" })).toBe(false);
		expect(blocked(c, "grep", { pattern: "x" })).toBe(false);
		expect(blocked(c, "grep", { pattern: "x", path: "src" })).toBe(false);
		expect(blocked(c, "glob", { path: "src/**/*.ts" })).toBe(false);
		expect(blocked(c, "write", { path: "src/new.ts", content: "" })).toBe(false);
		expect(blocked(c, "read", { path: "omp://hooks.md" })).toBe(false);
	});

	test("default is unconfined", () => {
		expect(blocked({ bash: "allow" }, "read", { path: ".git/config" })).toBe(false);
		expect(blocked({ confine: false }, "read", { path: "/etc/hosts" })).toBe(false);
	});
});

describe("confine skill reads", () => {
	const cache = realpathSync(mkdtempSync(join(tmpdir(), "t12-skills-")));
	const other = realpathSync(mkdtempSync(join(tmpdir(), "t12-other-")));
	mkdirSync(join(cache, "ponytail@abc", "ponytail"), { recursive: true });
	writeFileSync(join(cache, "ponytail@abc", "ponytail", "SKILL.md"), "");
	writeFileSync(join(other, "secret"), "");
	symlinkSync(other, join(cache, "link"));
	const c: GuardPolicy = { confine: true, bash: "allow", allow_read: [cache, `${other}/pub/**`] };
	const skill = join(cache, "ponytail@abc", "ponytail", "SKILL.md");

	test("skill:// reads pass, skill:// writes do not", () => {
		expect(blocked({ confine: true, bash: "allow" }, "read", { path: "skill://ponytail" })).toBe(false);
		expect(blocked({ confine: true, bash: "allow" }, "read", { path: "skill://ponytail/SKILL.md" })).toBe(false);
		expect(blocked({ confine: true, bash: "allow" }, "write", { path: "skill://ponytail/x", content: "" })).toBe(true);
	});

	test("absolute reads are blocked without allow_read", () => {
		expect(blocked({ confine: true, bash: "allow" }, "read", { path: skill })).toBe(true);
	});

	test("allow_read directory and glob permit reads", () => {
		expect(blocked(c, "read", { path: skill })).toBe(false);
		expect(blocked(c, "read", { path: join(cache, "ponytail@abc", "ponytail", "SKILL.md:1-20") })).toBe(false);
		expect(blocked(c, "read", { path: `${other}/pub/a.md` })).toBe(false);
		expect(blocked(c, "grep", { pattern: "x", path: join(cache, "ponytail@abc") })).toBe(false);
	});

	test("allow_read never permits writes", () => {
		expect(blocked(c, "write", { path: skill, content: "" })).toBe(true);
		expect(blocked(c, "edit", { input: `[${skill}#0000]\nPUT 1.=1:\n+x` })).toBe(true);
		expect(blocked(c, "write", { path: `${other}/pub/a.md`, content: "" })).toBe(true);
	});

	test("traversal, siblings, symlink escapes and relative entries stay blocked", () => {
		expect(blocked(c, "read", { path: join(cache, "..", "etc", "passwd") })).toBe(true);
		expect(blocked(c, "read", { path: `${cache}/ponytail@abc/../../etc/passwd` })).toBe(true);
		expect(blocked(c, "read", { path: `${cache}-sibling/x` })).toBe(true);
		expect(blocked(c, "read", { path: join(cache, "link", "secret") })).toBe(true);
		expect(blocked(c, "read", { path: `${other}/secret` })).toBe(true);
		expect(blocked({ confine: true, allow_read: ["relative/dir"] }, "read", { path: "relative/dir/x" })).toBe(false);
		expect(blocked({ confine: true, allow_read: ["relative/dir"] }, "read", { path: "/etc/passwd" })).toBe(true);
	});

	test("hidden still applies and .git inside cwd stays blocked", () => {
		expect(blocked({ ...c, hidden: ["tests/**"] }, "read", { path: "tests/a.ts" })).toBe(true);
		expect(blocked(c, "read", { path: ".git/config" })).toBe(true);
	});
});

describe("lane cage rewrite", () => {
	const wt = realpathSync(mkdtempSync(join(tmpdir(), "t12-omp-cage-")));
	mkdirSync(join(wt, "src"));
	const cage = ["/usr/bin/docker", "exec", "-w", "{cwd}", "t12-lane-x", "sh", "-c"];

	function handler(env: Record<string, string>) {
		const saved = { ...process.env };
		Object.assign(process.env, env);
		let h: ((e: { toolName: string; input: Record<string, unknown> }, ctx?: { cwd?: string }) => Promise<unknown>) | undefined;
		try {
			guard({ on: (_event, fn) => { h = fn; } });
		} finally {
			process.env = saved;
		}
		if (!h) throw new Error("guard registered no tool_call handler");
		return h;
	}

	test("an allowed bash call runs its command in the cage, in its cwd, with no host-only options", async () => {
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		const out = await h({ toolName: "bash", input: { command: "npm test", cwd: "src", name: "svc", timeout: 30 } }, { cwd: wt });
		expect(out).toEqual({ input: { command: `'/usr/bin/docker' 'exec' '-w' '${join(wt, "src")}' 't12-lane-x' 'sh' '-c' 'npm test'`, timeout: 30 } });
		expect(await h({ toolName: "read", input: { path: "src" } }, { cwd: wt })).toBeUndefined();
	});

	test("a bash cwd outside the worktree and an unusable T12_CAGE_EXEC are refused", async () => {
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		expect(await h({ toolName: "bash", input: { command: "ls", cwd: "/tmp" } }, { cwd: wt })).toMatchObject({ block: true });
		const bad = handler({ T12_CAGE_EXEC: "[]", T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		expect(await bad({ toolName: "read", input: { path: "src" } }, { cwd: wt })).toMatchObject({ block: true });
	});

	test("a command the worker copied from a rewritten call runs once in the cage, not in a cage inside the cage", async () => {
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		const once = `'/usr/bin/docker' 'exec' '-w' '${join(wt, "src")}' 't12-lane-x' 'sh' '-c' 'npm run e2e 2>&1 | tail -60'`;
		expect(await h({ toolName: "bash", input: { command: once } }, { cwd: wt })).toEqual({ input: { command: once } });
		const twice = `'/usr/bin/docker' 'exec' '-w' '${wt}' 't12-lane-x' 'sh' '-c' '${once.replaceAll("'", `'\\''`)}'`;
		expect(await h({ toolName: "bash", input: { command: twice } }, { cwd: wt })).toEqual({ input: { command: once } });
	});

	test("a copied cage line keeps the worktree bound and the policy", async () => {
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		const outside = `'/usr/bin/docker' 'exec' '-w' '/etc' 't12-lane-x' 'sh' '-c' 'ls'`;
		expect(await h({ toolName: "bash", input: { command: outside } }, { cwd: wt })).toMatchObject({ block: true });
		const other = `'/usr/bin/docker' 'exec' '-w' '${wt}' 't12-other' 'sh' '-c' 'ls'`;
		const wrappedOther = await h({ toolName: "bash", input: { command: other } }, { cwd: wt }) as { input: { command: string } };
		expect(wrappedOther.input.command.startsWith(`'/usr/bin/docker' 'exec' '-w' '${wt}' 't12-lane-x'`)).toBe(true);
		const dir = realpathSync(mkdtempSync(join(tmpdir(), "t12-omp-pol-")));
		const policyFile = join(dir, "guard.json");
		writeFileSync(policyFile, JSON.stringify({ no_tests: true, test_commands: [["npm", "test"]] }));
		const strict = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: policyFile });
		const tests = `'/usr/bin/docker' 'exec' '-w' '${wt}' 't12-lane-x' 'sh' '-c' 'npm test'`;
		expect(await strict({ toolName: "bash", input: { command: tests } }, { cwd: wt })).toMatchObject({ block: true });
	});
});

describe("command approvals", () => {
	function factory(mode: string | null, timeoutS = 1800) {
		const home = realpathSync(mkdtempSync(join(tmpdir(), "t12-omp-approvals-")));
		mkdirSync(join(home, "access"));
		if (mode !== null) writeFileSync(join(home, "access", "mode.json"), JSON.stringify({ mode, by: "op@example.com", at: "2026-11-24T10:00:00Z" }));
		const dir = join(home, "approvals");
		const policy: GuardPolicy = {
			no_tests: true,
			approvals: { dir, mode_file: join(home, "access", "mode.json"), request: "r-20261124-100000-aaaa", lane: "api", role: "engineer", session: "s1", timeout_s: timeoutS },
		};
		const asks = (): string[] => listAsks(dir);
		return { home, dir, policy, asks };
	}

	function decidingClock(dir: string, decision: Record<string, unknown> | null): AskClock {
		let t = Date.parse("2026-11-24T10:00:00Z");
		return {
			pollMs: 500,
			now: () => t,
			sleep: async ms => {
				t += ms;
				if (decision === null) return;
				for (const f of listAsks(dir)) {
					writeFileSync(join(dir, f.replace(/\.json$/, ".decision.json")), JSON.stringify(decision));
				}
			},
		};
	}

	test("in review mode an allowed command writes a pending ask and runs once someone allows it", async () => {
		const f = factory("review");
		const d = await askApproval(f.policy, { harness: "omp", command: "npm run build", cwd }, decidingClock(f.dir, { decision: "allow", by: "op@example.com" }));
		expect(d).toEqual({ block: false });
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask), "utf8"))).toEqual({
			id: basename(ask).replace(/\.json$/, ""),
			request: "r-20261124-100000-aaaa",
			lane: "api",
			role: "engineer",
			session: "s1",
			harness: "omp",
			command: "npm run build",
			cwd,
			asked_at: "2026-11-24T10:00:00Z",
			expires_at: "2026-11-24T10:30:00.000Z",
		});
	});

	test("a denial blocks the command with its reason", async () => {
		const f = factory("review");
		const d = await askApproval(f.policy, { harness: "omp", command: "rm -rf build", cwd }, decidingClock(f.dir, { decision: "deny", reason: "keep the build" }));
		expect(d).toEqual({ block: true, reason: "the command was denied: keep the build" });
	});

	test("outside review mode, or with no mode chosen, nothing asks", async () => {
		for (const mode of ["default", "auto", "turbo", null]) {
			const f = factory(mode);
			expect(await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, decidingClock(f.dir, null))).toEqual({ block: false });
			expect(f.asks()).toEqual([]);
		}
	});

	test("the ask lives in the folder of the hour it was asked", async () => {
		const f = factory("review");
		await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, decidingClock(f.dir, { decision: "allow" }));
		const [ask] = f.asks();
		expect(ask).toBe(join("2026-11-24T10", basename(ask)));
	});

	test("the wait stops when the session that asked ends", async () => {
		const f = factory("review");
		const start = Date.parse("2026-11-24T10:00:00Z");
		f.policy.approvals = { ...f.policy.approvals, expires_at: "2026-11-24T10:00:03Z" };
		let t = start;
		const clock: AskClock = { pollMs: 500, now: () => t, sleep: async ms => { t += ms; } };
		expect(await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, clock)).toEqual({ block: true, reason: TIMED_OUT });
		expect(t).toBe(start + 3000);
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask), "utf8"))).toMatchObject({ expires_at: "2026-11-24T10:00:03.000Z" });
		expect(JSON.parse(readFileSync(join(f.dir, ask.replace(/\.json$/, ".decision.json")), "utf8"))).toMatchObject({ decision: "deny", reason: TIMED_OUT });
	});

	test("an ask from a session that already ended stops at once", async () => {
		const f = factory("review");
		f.policy.approvals = { ...f.policy.approvals, expires_at: "2026-11-24T09:59:00Z" };
		let slept = 0;
		const clock: AskClock = { pollMs: 500, now: () => Date.parse("2026-11-24T10:00:00Z"), sleep: async ms => { slept += ms; } };
		expect(await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, clock)).toEqual({ block: true, reason: TIMED_OUT });
		expect(slept).toBe(0);
	});

	test("no one deciding in time blocks the command and records the timeout as the decision", async () => {
		const f = factory("review", 2);
		expect(await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, decidingClock(f.dir, null))).toEqual({ block: true, reason: TIMED_OUT });
		const [ask] = f.asks();
		const recorded = JSON.parse(readFileSync(join(f.dir, ask.replace(/\.json$/, ".decision.json")), "utf8"));
		expect(recorded).toMatchObject({ decision: "deny", reason: TIMED_OUT, observer: false });
	});

	test("a person's allow that lands as the wait runs out is kept and the command runs", async () => {
		const f = factory("review", 2);
		const start = Date.parse("2026-11-24T10:00:00Z");
		let t = start;
		const clock: AskClock = {
			pollMs: 500,
			now: () => {
				if (t >= start + 2000) {
					for (const a of f.asks()) {
						const file = join(f.dir, a.replace(/\.json$/, ".decision.json"));
						if (!existsSync(file)) writeFileSync(file, JSON.stringify({ decision: "allow", by: "op@example.com" }));
					}
				}
				return t;
			},
			sleep: async ms => {
				t += ms;
			},
		};
		expect(await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, clock)).toEqual({ block: false });
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask.replace(/\.json$/, ".decision.json")), "utf8"))).toMatchObject({ decision: "allow" });
	});

	test("an unreadable mode setting refuses the command", async () => {
		const f = factory(null);
		writeFileSync(join(f.home, "access", "mode.json"), "{not json");
		expect((await askApproval(f.policy, { harness: "omp", command: "ls", cwd }, decidingClock(f.dir, null))).block).toBe(true);
		expect(f.asks()).toEqual([]);
	});

	test("the extension asks for an allowed bash call and never for one its rules refuse", async () => {
		const f = factory("review");
		const policyFile = join(f.home, "guard.json");
		writeFileSync(policyFile, JSON.stringify(f.policy));
		const saved = { ...process.env };
		Object.assign(process.env, { T12_GUARD_POLICY: policyFile, T12_WORKTREE: cwd, T12_CAGE_EXEC: "" });
		let h: ((e: { toolName: string; input: Record<string, unknown> }, ctx?: { cwd?: string }) => Promise<unknown>) | undefined;
		try {
			guard({ on: (_event, fn) => { h = fn; } });
		} finally {
			process.env = saved;
		}
		if (!h) throw new Error("guard registered no tool_call handler");
		expect(await h({ toolName: "bash", input: { command: "go test ./..." } }, { cwd })).toMatchObject({ block: true });
		expect(f.asks()).toEqual([]);
		const pending = h({ toolName: "bash", input: { command: "go build ./..." } }, { cwd });
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask), "utf8"))).toMatchObject({ harness: "omp", command: "go build ./...", cwd });
		writeFileSync(join(f.dir, ask.replace(/\.json$/, ".decision.json")), JSON.stringify({ decision: "deny", reason: "not now" }));
		expect(await pending).toEqual({ block: true, reason: "the command was denied: not now" });
	});
});

function listAsks(dir: string): string[] {
	if (!existsSync(dir)) return [];
	return readdirSync(dir, { recursive: true, encoding: "utf8" }).filter(f => /^\d+-[0-9a-f]{6}\.json$/.test(basename(f))).sort();
}
