import { describe, expect, test } from "bun:test";
import { mkdtempSync, mkdirSync, realpathSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { GuardPolicy } from "../omp/guard";
import { claudeDecision } from "./guard-hook";

const worktree = realpathSync(mkdtempSync(join(tmpdir(), "t12-claude-guard-")));
mkdirSync(join(worktree, "src"));
writeFileSync(join(worktree, "src", "app.ts"), "export const x = 1;\n");

describe("claudeDecision", () => {
	test("allows mapped tools within policy and factory mcp__t12 tools with non-empty suffix", () => {
		const policy: GuardPolicy = { writable: ["src/**"], confine: true };
		expect(claudeDecision(policy, "Read", { file_path: join(worktree, "src", "app.ts") }, worktree).block).toBe(false);
		expect(claudeDecision(policy, "Write", { file_path: join(worktree, "src", "app.ts") }, worktree).block).toBe(false);
		expect(claudeDecision(policy, "mcp__t12__engineer_done", {}, worktree).block).toBe(false);
		expect(claudeDecision(policy, "mcp__t12__resolve-library-id", { libraryName: "hono" }, worktree).block).toBe(false);
	});

	test("denies unknown built-in or external MCP tools and empty mcp__t12__ suffix", () => {
		const policy: GuardPolicy = { writable: ["src/**"], confine: true };
		for (const tool of ["WebFetch", "WebSearch", "mcp__other__tool", "mcp__t12__", "Agent"]) {
			expect(claudeDecision(policy, tool, {}, worktree).block).toBe(true);
		}
	});
});

describe("claude hook CLI", () => {
	const hookScript = join(import.meta.dir, "guard-hook.ts");

	test("fails closed when confine is true and T12_WORKTREE is unset", () => {
		const policyFile = join(worktree, "confine.json");
		writeFileSync(policyFile, JSON.stringify({ confine: true, writable: ["src/**"] }));
		const env = { ...process.env, T12_GUARD_POLICY: policyFile };
		delete env.T12_WORKTREE;
		const res = Bun.spawnSync(["bun", hookScript], {
			stdin: Buffer.from(JSON.stringify({ tool_name: "Read", tool_input: { file_path: join(worktree, "src", "app.ts") }, cwd: worktree })),
			env,
		});
		expect(res.exitCode).toBe(0);
		expect(JSON.parse(res.stdout.toString()).hookSpecificOutput.permissionDecision).toBe("deny");
	});

	test("rewrites Bash inside symlinked T12_WORKTREE preserving the symlink prefix", () => {
		const policyFile = join(worktree, "open.json");
		writeFileSync(policyFile, JSON.stringify({ confine: true }));
		const linkParent = mkdtempSync(join(tmpdir(), "t12-claude-link-"));
		const link = join(linkParent, "wt");
		symlinkSync(worktree, link);
		const cage = JSON.stringify(["docker", "exec", "-w", "{cwd}", "lane", "sh", "-c"]);
		const res = Bun.spawnSync(["bun", hookScript], {
			stdin: Buffer.from(JSON.stringify({ tool_name: "Bash", tool_input: { command: "pwd" }, cwd: join(worktree, "src") })),
			env: { ...process.env, T12_GUARD_POLICY: policyFile, T12_WORKTREE: link, T12_CAGE_EXEC: cage },
		});
		expect(res.exitCode).toBe(0);
		const out = JSON.parse(res.stdout.toString()).hookSpecificOutput;
		expect(out.permissionDecision).toBe("allow");
		expect(out.updatedInput.command).toContain(`'-w' '${join(link, "src")}'`);
	});
});
