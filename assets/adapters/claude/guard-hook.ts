import { readFileSync } from "node:fs";
import { askApproval, cageWorkdir, CLAUDE_SERVER, type Decision, decide, formatCagedCommand, type GuardPolicy, loadCage, loadPolicyFile, resolveWorktree, uncage } from "../omp/guard.ts";

const TOOLS: Record<string, string> = {
	Read: "read",
	Write: "write",
	Edit: "edit",
	MultiEdit: "edit",
	NotebookEdit: "edit",
	Grep: "grep",
	Glob: "glob",
	Bash: "bash",
};

const MCP_PREFIX = `mcp__${CLAUDE_SERVER}__`;

export function claudeDecision(
	policy: GuardPolicy | null | undefined,
	toolName: string,
	input: Record<string, unknown> | null | undefined,
	cwd: string,
): Decision {
	const i = input ?? {};
	const path = i.file_path ?? i.notebook_path ?? i.path;
	const hasAllowlist = Array.isArray(policy?.allowed_tools);
	if (toolName.startsWith(MCP_PREFIX)) {
		const stripped = toolName.slice(MCP_PREFIX.length);
		if (!stripped) return { block: true, reason: `MCP tool ${toolName} has an empty name` };
		const d = decide(policy, stripped, path === undefined ? i : { ...i, path }, cwd);
		if (!hasAllowlist && d.block && d.reason?.includes("not in the allowlist")) return { block: false };
		return d;
	}
	const mapped = TOOLS[toolName];
	if (!mapped && !hasAllowlist) {
		return { block: true, reason: `tool ${toolName} is not allowed in turbo-12f workers` };
	}
	return decide(policy, mapped ?? toolName, path === undefined ? i : { ...i, path }, cwd);
}

type Answer = { block: true; reason: string } | { block: false; input?: Record<string, unknown> };

function answer(a: Answer): string {
	return JSON.stringify({
		hookSpecificOutput: {
			hookEventName: "PreToolUse",
			permissionDecision: a.block ? "deny" : "allow",
			permissionDecisionReason: a.block ? a.reason : "allowed by the guard policy",
			...(!a.block && a.input ? { updatedInput: a.input } : {}),
		},
	});
}

async function main(): Promise<Answer> {
	let policy: GuardPolicy | null = null;
	const file = process.env.T12_GUARD_POLICY;
	if (file) {
		const loaded = loadPolicyFile(file);
		if ("error" in loaded) {
			return { block: true, reason: `guard policy unreadable (${loaded.error}); all tools refused` };
		}
		policy = loaded.policy;
	}
	const cage = loadCage(process.env.T12_CAGE_EXEC);
	if (cage !== null && "error" in cage) return { block: true, reason: `T12_CAGE_EXEC is unusable (${cage.error}); all tools refused` };
	let event: { tool_name?: unknown; tool_input?: Record<string, unknown>; cwd?: unknown };
	try {
		event = JSON.parse(readFileSync(0, "utf8"));
	} catch (e) {
		return { block: true, reason: `hook input unreadable (${e instanceof Error ? e.message : String(e)})` };
	}
	const given = process.env.T12_WORKTREE ?? "";
	const worktree = resolveWorktree(given);
	if (policy?.confine === true && worktree === "") {
		return { block: true, reason: "T12_WORKTREE is unset while confine policy is active; all tools refused" };
	}
	const cwd = typeof event.cwd === "string" && event.cwd !== "" ? event.cwd : process.cwd();
	if (typeof event.tool_name !== "string" || event.tool_name === "") return { block: true, reason: "tool call is missing a tool name" };
	const tool = event.tool_name;
	const input = event.tool_input ?? {};
	const raw = typeof input.command === "string" ? input.command : "";
	const wrapped = cage !== null && tool === "Bash" ? uncage(cage, raw) : null;
	const d = claudeDecision(policy, tool, wrapped === null ? input : { ...input, command: wrapped.command }, worktree || cwd);
	if (d.block) return { block: true, reason: d.reason ?? "blocked by guard policy" };
	if (tool !== "Bash") return { block: false };
	const command = wrapped?.command ?? raw;
	let line: string | undefined;
	let where = cwd;
	if (cage !== null) {
		if (worktree === "") return { block: true, reason: "T12_WORKTREE is unset; a command cannot be put in the lane cage" };
		const target = wrapped !== null ? wrapped.dir : cwd;
		const dir = cageWorkdir(given, target);
		if (dir === null) return { block: true, reason: `Bash working directory ${target} is outside the lane worktree` };
		line = formatCagedCommand(cage, dir, command);
		where = dir;
	}
	const asked = await askApproval(policy, { harness: "claude", command, cwd: where });
	if (asked.block) return { block: true, reason: asked.reason ?? "the command was denied" };
	return line === undefined ? { block: false } : { block: false, input: { ...input, command: line } };
}

if (import.meta.main) process.stdout.write(answer(await main()));
