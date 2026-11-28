import { describe, expect, test } from "bun:test";
import { mkdtempSync, mkdirSync, realpathSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { decideAgyHook } from "./guard-hook";

const worktree = realpathSync(mkdtempSync(join(tmpdir(), "t12-agy-inv-")));
const outside = realpathSync(mkdtempSync(join(tmpdir(), "t12-agy-out-")));
mkdirSync(join(worktree, "src"));
symlinkSync(outside, join(worktree, "escape"));
const cage = ["/usr/bin/docker", "exec", "-w", "{cwd}", "t12-lane-x", "sh", "-c"];

describe("run_command invariants", () => {
	test("a cage working directory that leaves the worktree through a symlink is refused", () => {
		for (const Cwd of [join(worktree, "escape"), join(worktree, "escape", "deeper")]) {
			const res = decideAgyHook({ toolCall: { name: "run_command", args: { CommandLine: "ls", Cwd } } }, {}, worktree, "engineer", cage);
			expect(res.decision).toBe("deny");
		}
	});
});
