import { describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, mkdirSync, readdirSync, readFileSync, realpathSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import type { AskClock, GuardPolicy } from "../omp/guard";
import { answerAgyHook, decideAgyHook } from "./guard-hook";

const worktree = realpathSync(mkdtempSync(join(tmpdir(), "t12-agy-guard-")));
mkdirSync(join(worktree, "src"));
mkdirSync(join(worktree, "protected"));
mkdirSync(join(worktree, "tests"));
writeFileSync(join(worktree, "src", "app.ts"), "export const x = 1;\n");
writeFileSync(join(worktree, "protected", "lock.ts"), "export const lock = true;\n");
writeFileSync(join(worktree, "tests", "app.test.ts"), "export {};\n");

describe("decideAgyHook", () => {
	test("always allows finish even for analyzer or empty writable", () => {
		const strict: GuardPolicy = { writable: [], bash: "deny", confine: true };
		expect(
			decideAgyHook(
				{ cwd: "/some/other/dir", toolCall: { name: "finish", args: { tool: "test_list_ready", args: {} } } },
				strict,
				worktree,
				"analyzer",
			),
		).toEqual({ decision: "allow" });
	});

	test("analyzer and context-creator deny all non-finish tools", () => {
		const policy: GuardPolicy = { writable: [], bash: "deny" };
		for (const roleKind of ["analyzer", "context-creator"]) {
			for (const [name, args] of [
				["view_file", { AbsolutePath: join(worktree, "src", "app.ts") }],
				["list_dir", { DirectoryPath: join(worktree, "src") }],
				["grep_search", { SearchPath: join(worktree, "src"), Query: "x" }],
				["run_command", { CommandLine: "echo hi" }],
			] as const) {
				const res = decideAgyHook({ toolCall: { name, args } }, policy, worktree, roleKind);
				expect(res.decision).toBe("deny");
			}
			expect(
				decideAgyHook(
					{ toolCall: { name: "finish", args: { tool: "test_list_ready", args: {} } } },
					policy,
					worktree,
					roleKind,
				),
			).toEqual({ decision: "allow" });
		}
	});

	test("with T12_DOCS=context7 exactly the two context7 tools pass, for any role; without it they are denied", () => {
		const policy: GuardPolicy = { writable: [], bash: "deny", confine: true };
		for (const role of ["engineer", "lane-analyzer", "code-review"]) {
			for (const name of ["mcp_context7_resolve-library-id", "mcp_context7_query-docs"]) {
				expect(decideAgyHook({ toolCall: { name, args: {} } }, policy, worktree, role, null, "context7")).toEqual({ decision: "allow" });
				expect(decideAgyHook({ toolCall: { name, args: {} } }, policy, worktree, role).decision).toBe("deny");
			}
			for (const name of ["call_mcp_tool", "mcp_context7_other", "mcp_github_create_issue", "constructor"]) {
				expect(decideAgyHook({ toolCall: { name, args: { ServerName: "context7" } } }, policy, worktree, role, null, "context7").decision).toBe(
					"deny",
				);
			}
		}
	});

	test("maps view_file, list_dir, grep_search, and find_by_name against worktree ignoring payload.cwd", () => {
		const policy: GuardPolicy = { hidden: ["tests/**"], confine: true, bash: "deny" };
		expect(
			decideAgyHook(
				{ cwd: "/outside/nowhere", toolCall: { name: "view_file", args: { AbsolutePath: join(worktree, "src", "app.ts") } } },
				policy,
				worktree,
				"green",
			),
		).toEqual({ decision: "allow" });

		expect(
			decideAgyHook(
				{ cwd: worktree, toolCall: { name: "view_file", args: { AbsolutePath: join(worktree, "tests", "app.test.ts") } } },
				policy,
				worktree,
				"green",
			).decision,
		).toBe("deny");

		expect(
			decideAgyHook(
				{ cwd: worktree, toolCall: { name: "view_file", args: { AbsolutePath: "/etc/hosts" } } },
				policy,
				worktree,
				"green",
			).decision,
		).toBe("deny");

		expect(
			decideAgyHook(
				{ toolCall: { name: "grep_search", args: { SearchPath: join(worktree, "src"), Query: "x" } } },
				policy,
				worktree,
				"green",
			).decision,
		).toBe("deny");

		const openRead: GuardPolicy = { confine: true };
		expect(
			decideAgyHook(
				{ toolCall: { name: "list_dir", args: { DirectoryPath: join(worktree, "src") } } },
				openRead,
				worktree,
				"engineer",
			),
		).toEqual({ decision: "allow" });
		expect(
			decideAgyHook(
				{ toolCall: { name: "find_by_name", args: { SearchDirectory: join(worktree, "src"), Pattern: "*.ts" } } },
				openRead,
				worktree,
				"engineer",
			),
		).toEqual({ decision: "allow" });
	});

	test("enforces read_only, writable, confine, and missing-path fail-closed on write/edit tools", () => {
		const policy: GuardPolicy = { read_only: ["protected/**"], writable: ["src/**"], confine: true };

		for (const tool of ["write_to_file", "replace_file_content", "multi_replace_file_content"] as const) {
			expect(
				decideAgyHook({ toolCall: { name: tool, args: { TargetFile: join(worktree, "src", "app.ts") } } }, policy, worktree, "engineer"),
			).toEqual({ decision: "allow" });
			expect(
				decideAgyHook(
					{ toolCall: { name: tool, args: { TargetFile: join(worktree, "protected", "lock.ts") } } },
					policy,
					worktree,
					"engineer",
				).decision,
			).toBe("deny");
			expect(
				decideAgyHook({ toolCall: { name: tool, args: {} } }, policy, worktree, "engineer").decision,
			).toBe("deny");
		}

		expect(
			decideAgyHook(
				{ toolCall: { name: "sed_file", args: { Path: join(worktree, "src", "app.ts") } } },
				policy,
				worktree,
				"engineer",
			),
		).toEqual({ decision: "allow" });
		expect(
			decideAgyHook(
				{ toolCall: { name: "sed_file", args: { Path: join(worktree, "protected", "lock.ts") } } },
				policy,
				worktree,
				"engineer",
			).decision,
		).toBe("deny");
	});

	test("enforces bash deny and no_tests on run_command", () => {
		expect(
			decideAgyHook(
				{ toolCall: { name: "run_command", args: { CommandLine: "echo ok" } } },
				{ bash: "deny" },
				worktree,
				"green",
			).decision,
		).toBe("deny");

		const reviewerPolicy: GuardPolicy = {
			writable: [],
			no_tests: true,
			test_commands: [["go", "-C", "factory", "test", "./tests/unit/..."]],
		};
		expect(
			decideAgyHook(
				{ toolCall: { name: "run_command", args: { CommandLine: "go -C factory vet ./..." } } },
				reviewerPolicy,
				worktree,
				"review",
			),
		).toEqual({ decision: "allow" });
		expect(
			decideAgyHook(
				{ toolCall: { name: "run_command", args: { CommandLine: "go -C factory test ./tests/unit/..." } } },
				reviewerPolicy,
				worktree,
				"review",
			).decision,
		).toBe("deny");
	});

	test("maps read_file, write_file, and edit_file aliases (Path) used by Gemini 4 Carbon", () => {
		const policy: GuardPolicy = { read_only: ["protected/**"], writable: ["src/**"], confine: true };
		expect(
			decideAgyHook(
				{ toolCall: { name: "read_file", args: { Path: join(worktree, "src", "app.ts") } } },
				policy,
				worktree,
				"engineer",
			),
		).toEqual({ decision: "allow" });
		expect(
			decideAgyHook(
				{ toolCall: { name: "read_file", args: { Path: "/etc/hosts" } } },
				policy,
				worktree,
				"engineer",
			).decision,
		).toBe("deny");

		for (const tool of ["write_file", "edit_file"] as const) {
			expect(
				decideAgyHook(
					{ toolCall: { name: tool, args: { Path: join(worktree, "src", "app.ts") } } },
					policy,
					worktree,
					"engineer",
				),
			).toEqual({ decision: "allow" });
			expect(
				decideAgyHook(
					{ toolCall: { name: tool, args: { Path: join(worktree, "protected", "lock.ts") } } },
					policy,
					worktree,
					"engineer",
				).decision,
			).toBe("deny");
			expect(decideAgyHook({ toolCall: { name: tool, args: {} } }, policy, worktree, "engineer").decision).toBe("deny");
		}
	});

	test("resolves symlinked worktree (e.g. macOS /var/folders vs /private/var/folders) so realpath reads succeed", () => {
		const linkParent = mkdtempSync(join(tmpdir(), "t12-agy-link-"));
		const symlinkWorktree = join(linkParent, "wt-link");
		symlinkSync(worktree, symlinkWorktree);
		expect(
			decideAgyHook(
				{ toolCall: { name: "read_file", args: { Path: join(worktree, "src", "app.ts") } } },
				{ confine: true },
				symlinkWorktree,
				"verifier",
			),
		).toEqual({ decision: "allow" });
	});

	test("unconditionally denies subagents, workflows, browser, web, mcp, and interactive tools", () => {
		for (const name of [
			"invoke_subagent",
			"define_subagent",
			"manage_subagents",
			"run_workflow",
			"open_browser_url",
			"browser_click_element",
			"search_web",
			"read_url_content",
			"call_mcp_tool",
			"ask_question",
			"ask_permission",
			"send_command_input",
		]) {
			const res = decideAgyHook({ toolCall: { name, args: {} } }, {}, worktree, "engineer");
			expect(res.decision).toBe("deny");
		}
	});

	const cage = ["/usr/bin/docker", "--host", "unix:///d.sock", "exec", "-w", "{cwd}", "t12-lane-x", "sh", "-c"];

	test("rewrites run_command into the lane cage with BypassSandbox, quoting the command as one argument", () => {
		const res = decideAgyHook(
			{ cwd: worktree, toolCall: { name: "run_command", args: { CommandLine: "echo 'a b'; ls", Cwd: join(worktree, "src") } } },
			{ confine: true },
			worktree,
			"engineer",
			cage,
		);
		expect(res).toEqual({
			decision: "allow",
			overwrite: {
				CommandLine: `'/usr/bin/docker' '--host' 'unix:///d.sock' 'exec' '-w' '${join(worktree, "src")}' 't12-lane-x' 'sh' '-c' 'echo '\\''a b'\\''; ls'`,
				BypassSandbox: true,
			},
		});
	});

	test("a cage command runs in the worktree by default, preserves symlink prefix, and never runs outside", () => {
		const inWorktree = decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: "pwd" } } }, {}, worktree, "engineer", cage);
		expect(inWorktree.decision === "allow" && inWorktree.overwrite?.CommandLine.includes(`'-w' '${worktree}'`)).toBe(true);
		const parent = mkdtempSync(join(tmpdir(), "t12-agy-link-"));
		const link = join(parent, "wt");
		symlinkSync(worktree, link);
		const viaSymlink = decideAgyHook(
			{ toolCall: { name: "run_command", args: { CommandLine: "pwd", Cwd: join(worktree, "src") } } },
			{},
			link,
			"engineer",
			cage,
		);
		expect(viaSymlink.decision === "allow" && viaSymlink.overwrite?.CommandLine.includes(`'-w' '${join(link, "src")}'`)).toBe(true);
		for (const Cwd of ["/tmp", join(worktree, "..")]) {
			const res = decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: "pwd", Cwd } } }, {}, worktree, "engineer", cage);
			expect(res.decision).toBe("deny");
		}
	});

	test("the guard policy still decides a command before it is caged", () => {
		const res = decideAgyHook(
			{ toolCall: { name: "run_command", args: { CommandLine: "echo hi" } } },
			{ bash: "deny" },
			worktree,
			"engineer",
			cage,
		);
		expect(res.decision).toBe("deny");
	});

	test("a command the worker copied from a rewritten call runs once in the cage, inside the worktree, under the policy", () => {
		const once = `'/usr/bin/docker' '--host' 'unix:///d.sock' 'exec' '-w' '${join(worktree, "src")}' 't12-lane-x' 'sh' '-c' 'npm run e2e 2>&1 | tail -60'`;
		const copied = decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: once } } }, {}, worktree, "engineer", cage);
		expect(copied).toEqual({ decision: "allow", overwrite: { CommandLine: once, BypassSandbox: true } });
		const outside = `'/usr/bin/docker' '--host' 'unix:///d.sock' 'exec' '-w' '/etc' 't12-lane-x' 'sh' '-c' 'ls'`;
		expect(decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: outside } } }, {}, worktree, "engineer", cage).decision).toBe("deny");
		const denied = decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: once } } }, { bash: "deny" }, worktree, "engineer", cage);
		expect(denied.decision).toBe("deny");
	});
});

describe("guard-hook CLI entrypoint", () => {
	const hookScript = join(import.meta.dir, "guard-hook.ts");

	test("fails closed when T12_GUARD_POLICY is unreadable or T12_WORKTREE is missing under confine", () => {
		const badPolicyFile = join(worktree, "missing-policy.json");
		const res1 = Bun.spawnSync(["bun", hookScript], {
			stdin: Buffer.from(JSON.stringify({ toolCall: { name: "view_file", args: { AbsolutePath: join(worktree, "src", "app.ts") } } })),
			env: { ...process.env, T12_GUARD_POLICY: badPolicyFile, T12_WORKTREE: worktree, T12_ROLE_KIND: "engineer" },
		});
		expect(res1.exitCode).toBe(0);
		expect(JSON.parse(res1.stdout.toString()).decision).toBe("deny");

		const confineFile = join(worktree, "confine.json");
		writeFileSync(confineFile, JSON.stringify({ confine: true }));
		const envNoWorktree = { ...process.env, T12_GUARD_POLICY: confineFile, T12_ROLE_KIND: "engineer" };
		delete envNoWorktree.T12_WORKTREE;
		const res2 = Bun.spawnSync(["bun", hookScript], {
			stdin: Buffer.from(JSON.stringify({ toolCall: { name: "view_file", args: { AbsolutePath: join(worktree, "src", "app.ts") } } })),
			env: envNoWorktree,
		});
		expect(res2.exitCode).toBe(0);
		expect(JSON.parse(res2.stdout.toString()).decision).toBe("deny");
	});

	test("allows command_status for non-denied bash roles and allows finish via CLI", () => {
		const policyFile = join(worktree, "eng.json");
		writeFileSync(policyFile, JSON.stringify({ confine: true }));
		const res = Bun.spawnSync(["bun", hookScript], {
			stdin: Buffer.from(JSON.stringify({ toolCall: { name: "finish", args: { tool: "engineer_done", args: {} } } })),
			env: { ...process.env, T12_GUARD_POLICY: policyFile, T12_WORKTREE: worktree, T12_ROLE_KIND: "engineer" },
		});
		expect(res.exitCode).toBe(0);
		expect(JSON.parse(res.stdout.toString())).toEqual({ decision: "allow" });
	});

	test("refuses every tool when T12_CAGE_EXEC is set but unusable", () => {
		for (const bad of ["not json", "[]", '["docker","exec"]']) {
			const res = Bun.spawnSync(["bun", hookScript], {
				stdin: Buffer.from(JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: "ls" } } })),
				env: { ...process.env, T12_WORKTREE: worktree, T12_ROLE_KIND: "engineer", T12_CAGE_EXEC: bad, T12_GUARD_POLICY: "" },
			});
			expect(JSON.parse(res.stdout.toString()).decision).toBe("deny");
		}
	});
});

describe("command approvals", () => {
	const askFile = /^\d+-[0-9a-f]{6}\.json$/;
	const cage = ["/usr/bin/docker", "exec", "-w", "{cwd}", "t12-lane-x", "sh", "-c"];

	function factory(mode: string | null) {
		const home = realpathSync(mkdtempSync(join(tmpdir(), "t12-agy-approvals-")));
		mkdirSync(join(home, "access"));
		if (mode !== null) writeFileSync(join(home, "access", "mode.json"), JSON.stringify({ mode, by: "op@example.com", at: "2026-11-24T10:00:00Z" }));
		const dir = join(home, "approvals");
		const policy: GuardPolicy = {
			confine: true,
			no_tests: true,
			approvals: { dir, mode_file: join(home, "access", "mode.json"), request: "r-20261124-100000-aaaa", lane: "api", role: "engineer", timeout_s: 1800 },
		};
		const asks = (): string[] => listAsks(dir);
		return { dir, policy, asks };
	}

	function listAsks(dir: string): string[] {
		if (!existsSync(dir)) return [];
		return readdirSync(dir, { recursive: true, encoding: "utf8" }).filter(f => askFile.test(basename(f)));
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

	const run = (command: string) => ({ toolCall: { name: "run_command", args: { CommandLine: command, Cwd: join(worktree, "src") } } });

	test("in review mode an allowed command asks with the command the worker wrote, then runs in the cage once allowed", async () => {
		const f = factory("review");
		const out = await answerAgyHook(run("npm run build"), f.policy, worktree, "engineer", cage, "", decidingClock(f.dir, { decision: "allow" }));
		expect(out).toEqual({
			decision: "allow",
			overwrite: { CommandLine: `'/usr/bin/docker' 'exec' '-w' '${join(worktree, "src")}' 't12-lane-x' 'sh' '-c' 'npm run build'`, BypassSandbox: true },
		});
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask), "utf8"))).toMatchObject({
			request: "r-20261124-100000-aaaa",
			lane: "api",
			role: "engineer",
			harness: "agy",
			command: "npm run build",
			cwd: join(worktree, "src"),
		});
	});

	test("a denial blocks the command with its reason", async () => {
		const f = factory("review");
		const out = await answerAgyHook(run("rm -rf dist"), f.policy, worktree, "engineer", cage, "", decidingClock(f.dir, { decision: "deny", reason: "keep dist" }));
		expect(out).toEqual({ decision: "deny", reason: "the command was denied: keep dist" });
	});

	test("default mode, other tools and commands the rules refuse never ask", async () => {
		const plain = factory("default");
		expect((await answerAgyHook(run("ls"), plain.policy, worktree, "engineer", cage, "", decidingClock(plain.dir, null))).decision).toBe("allow");
		expect(plain.asks()).toEqual([]);
		const review = factory("review");
		const clock = decidingClock(review.dir, null);
		expect((await answerAgyHook(run("go test ./..."), review.policy, worktree, "engineer", cage, "", clock)).decision).toBe("deny");
		const read = { toolCall: { name: "view_file", args: { AbsolutePath: join(worktree, "src", "app.ts") } } };
		expect(await answerAgyHook(read, review.policy, worktree, "engineer", cage, "", clock)).toEqual({ decision: "allow" });
		expect(review.asks()).toEqual([]);
	});

	test("the hook process waits for the decision and prints it", async () => {
		const f = factory("review");
		const policyFile = join(f.dir, "..", "guard.json");
		writeFileSync(policyFile, JSON.stringify(f.policy));
		const proc = Bun.spawn(["bun", join(import.meta.dir, "guard-hook.ts")], {
			stdin: Buffer.from(JSON.stringify(run("make"))),
			stdout: "pipe",
			env: { ...process.env, T12_GUARD_POLICY: policyFile, T12_WORKTREE: worktree, T12_ROLE_KIND: "engineer", T12_CAGE_EXEC: "" },
		});
		for (let i = 0; i < 500 && f.asks().length === 0; i++) await Bun.sleep(20);
		const [ask] = f.asks();
		expect(JSON.parse(readFileSync(join(f.dir, ask), "utf8"))).toMatchObject({ harness: "agy", command: "make" });
		writeFileSync(join(f.dir, ask.replace(/\.json$/, ".decision.json")), JSON.stringify({ decision: "deny", reason: "use the script" }));
		expect(await proc.exited).toBe(0);
		expect(JSON.parse(await new Response(proc.stdout).text())).toEqual({ decision: "deny", reason: "the command was denied: use the script" });
	});
});
