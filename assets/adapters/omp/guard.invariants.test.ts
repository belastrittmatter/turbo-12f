import { describe, expect, test } from "bun:test";
import { mkdtempSync, mkdirSync, realpathSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import guard, { cageCommand, insideWorktree } from "./guard";

const wt = realpathSync(mkdtempSync(join(tmpdir(), "t12-omp-inv-")));
const outside = realpathSync(mkdtempSync(join(tmpdir(), "t12-omp-out-")));
mkdirSync(join(wt, "src"));
symlinkSync(outside, join(wt, "escape"));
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

describe("lane cage rewrite invariants", () => {
	test("a bash call keeps no named service, pty or notify option: they would run on the host", async () => {
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		const out = (await h({ toolName: "bash", input: { command: "npm run dev", name: "svc", pty: true, notify: true, timeout: 30 } }, { cwd: wt })) as {
			input: Record<string, unknown>;
		};
		expect(Object.keys(out.input).sort()).toEqual(["command", "timeout"]);
	});

	test("a directory that leaves the worktree through a symlink is outside it", async () => {
		expect(insideWorktree(wt, "src")).toBe(true);
		expect(insideWorktree(wt, "escape")).toBe(false);
		expect(insideWorktree(wt, join("escape", "deeper"))).toBe(false);
		expect(cageCommand(cage, wt, "escape", "ls")).toBeNull();
		const h = handler({ T12_CAGE_EXEC: JSON.stringify(cage), T12_WORKTREE: wt, T12_GUARD_POLICY: "" });
		expect(await h({ toolName: "bash", input: { command: "ls", cwd: "escape" } }, { cwd: wt })).toMatchObject({ block: true });
	});
});
