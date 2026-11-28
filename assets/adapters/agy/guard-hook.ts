import { readFileSync } from "node:fs";
import { askApproval, type AskClock, cageCommand, decide, DOCS_CONTRACT, loadCage, loadPolicyFile, resolveWorktree, uncage, type GuardPolicy } from "../omp/guard";

export interface AgyToolCall {
	id?: string;
	name?: string;
	args?: Record<string, unknown>;
}

export interface AgyHookInput {
	cwd?: string;
	toolCall?: AgyToolCall;
}

export type AgyHookOutput =
	| { decision: "allow"; overwrite?: { CommandLine: string; BypassSandbox: true } }
	| { decision: "deny"; reason: string };

const ALLOW: AgyHookOutput = { decision: "allow" };
const deny = (reason: string): AgyHookOutput => ({ decision: "deny", reason });

function intoCage(cage: string[], args: Record<string, unknown>, payloadCwd: string | undefined, worktree: string): AgyHookOutput {
	const command = getString(args, "CommandLine");
	if (command === undefined) return deny("run_command is missing CommandLine");
	const cwd = getString(args, "Cwd") ?? payloadCwd ?? worktree;
	const line = cageCommand(cage, worktree, cwd, command);
	if (line === null) return deny(`run_command working directory ${cwd} is outside the lane worktree`);
	return { decision: "allow", overwrite: { CommandLine: line, BypassSandbox: true } };
}

function isRecord(v: unknown): v is Record<string, unknown> {
	return typeof v === "object" && v !== null && !Array.isArray(v);
}

function getString(args: Record<string, unknown>, key: string): string | undefined {
	const v = args[key];
	return typeof v === "string" && v !== "" ? v : undefined;
}

function policyRestrictsPaths(policy: GuardPolicy | null | undefined): boolean {
	if (!policy) return false;
	return (
		(Array.isArray(policy.hidden) && policy.hidden.length > 0) ||
		(Array.isArray(policy.read_only) && policy.read_only.length > 0) ||
		Array.isArray(policy.writable) ||
		policy.confine === true
	);
}

export const DOCS_TOOLS: Record<string, true> = Object.fromEntries(
	DOCS_CONTRACT.tools.map(tool => [`mcp_${DOCS_CONTRACT.server}_${tool}`, true as const]),
);

export function decideAgyHook(
	payload: AgyHookInput,
	policy: GuardPolicy | null | undefined,
	worktree: string,
	roleKind: string,
	cage: string[] | null = null,
	docs = "",
): AgyHookOutput {
	const toolName = payload.toolCall?.name ?? "";
	const args = isRecord(payload.toolCall?.args) ? payload.toolCall.args : {};
	const resolvedWorktree = resolveWorktree(worktree);

	if (toolName === "finish") {
		return ALLOW;
	}
	if (toolName === "") {
		return deny("tool call is missing a tool name");
	}
	if (docs === DOCS_CONTRACT.server && DOCS_TOOLS[toolName] === true) {
		return ALLOW;
	}
	if (roleKind === "analyzer") {
		return deny(`tool ${toolName} is disabled for the analyzer role; finish directly with test_list_ready or escalate`);
	}
	if (roleKind === "context-creator") {
		return deny(`tool ${toolName} is disabled for the context-creator role; answer using finish`);
	}
	if (policy?.confine === true && resolvedWorktree === "") {
		return deny("T12_WORKTREE is unset while confine policy is active; all tools refused");
	}

	const check = (mappedTool: string, mappedInput: Record<string, unknown>): AgyHookOutput => {
		const d = decide(policy, mappedTool, mappedInput, resolvedWorktree);
		return d.block ? deny(d.reason ?? "blocked by guard policy") : ALLOW;
	};

	const checkPathTool = (
		mappedTool: "read" | "find" | "grep" | "write" | "edit",
		target: string | undefined,
		requireTargetWhenRestricted: boolean,
	): AgyHookOutput => {
		if (target === undefined) {
			if (requireTargetWhenRestricted && policyRestrictsPaths(policy)) {
				return deny(`${toolName} is missing an explicit target file path`);
			}
			return check(mappedTool, {});
		}
		return check(mappedTool, { path: target });
	};

	switch (toolName) {
		case "view_file":
		case "read_file":
			return checkPathTool("read", getString(args, "AbsolutePath") ?? getString(args, "Path"), true);
		case "list_dir":
			return checkPathTool("find", getString(args, "DirectoryPath") ?? getString(args, "Path"), false);
		case "grep_search":
			return checkPathTool("grep", getString(args, "SearchPath") ?? getString(args, "Path"), false);
		case "find_by_name":
			return checkPathTool("find", getString(args, "SearchDirectory") ?? getString(args, "Path"), false);
		case "write_to_file":
		case "write_file":
			return checkPathTool("write", getString(args, "TargetFile") ?? getString(args, "Path"), true);
		case "replace_file_content":
		case "multi_replace_file_content":
		case "edit_file":
		case "sed_file":
			return checkPathTool("edit", getString(args, "TargetFile") ?? getString(args, "Path"), true);
		case "run_command": {
			const raw = getString(args, "CommandLine");
			const wrapped = cage !== null && raw !== undefined ? uncage(cage, raw) : null;
			const call = wrapped === null ? args : { ...args, CommandLine: wrapped.command, Cwd: wrapped.dir };
			const d = check("bash", { command: call.CommandLine });
			if (d.decision !== "allow" || cage === null) return d;
			if (resolvedWorktree === "") return deny("T12_WORKTREE is unset; a command cannot be put in the lane cage");
			return intoCage(cage, call, payload.cwd, worktree);
		}
		case "command_status":
		case "wait":
		case "wait_5_seconds":
			if (policy?.bash !== undefined && policy.bash !== "allow") {
				return deny(`${toolName} is disabled while shell execution is restricted`);
			}
			return ALLOW;
		default:
			return deny(`tool ${toolName} is disabled in turbo-12f workers`);
	}
}

export async function answerAgyHook(
	payload: AgyHookInput,
	policy: GuardPolicy | null | undefined,
	worktree: string,
	roleKind: string,
	cage: string[] | null = null,
	docs = "",
	clock?: AskClock,
): Promise<AgyHookOutput> {
	const out = decideAgyHook(payload, policy, worktree, roleKind, cage, docs);
	if (out.decision !== "allow" || payload.toolCall?.name !== "run_command") return out;
	const args = isRecord(payload.toolCall.args) ? payload.toolCall.args : {};
	const raw = getString(args, "CommandLine") ?? "";
	const wrapped = cage !== null ? uncage(cage, raw) : null;
	const cwd = wrapped?.dir ?? getString(args, "Cwd") ?? payload.cwd ?? resolveWorktree(worktree);
	const asked = await askApproval(policy, { harness: "agy", command: wrapped?.command ?? raw, cwd }, clock);
	return asked.block ? deny(asked.reason ?? "the command was denied") : out;
}

function parseHookInput(raw: string): AgyHookInput | { error: string } {
	try {
		const parsed: unknown = JSON.parse(raw);
		if (!isRecord(parsed)) return { error: "hook input must be a JSON object" };
		const toolCallRaw = parsed.toolCall;
		if (toolCallRaw !== undefined && !isRecord(toolCallRaw)) {
			return { error: "toolCall must be a JSON object" };
		}
		return {
			cwd: typeof parsed.cwd === "string" ? parsed.cwd : undefined,
			toolCall: isRecord(toolCallRaw)
				? {
						id: typeof toolCallRaw.id === "string" ? toolCallRaw.id : undefined,
						name: typeof toolCallRaw.name === "string" ? toolCallRaw.name : undefined,
						args: isRecord(toolCallRaw.args) ? toolCallRaw.args : undefined,
					}
				: undefined,
		};
	} catch (e) {
		return { error: e instanceof Error ? e.message : String(e) };
	}
}

async function runCli(): Promise<void> {
	const rawStdin = readFileSync(0, "utf8");
	const input = parseHookInput(rawStdin);
	if ("error" in input) {
		process.stdout.write(`${JSON.stringify(deny(`invalid hook stdin (${input.error})`))}\n`);
		return;
	}
	const policyFile = process.env.T12_GUARD_POLICY ?? "";
	let policy: GuardPolicy | null = null;
	if (policyFile !== "") {
		const loaded = loadPolicyFile(policyFile);
		if ("error" in loaded) {
			process.stdout.write(`${JSON.stringify(deny(`guard policy unreadable (${loaded.error}); all tools refused`))}\n`);
			return;
		}
		policy = loaded.policy;
	}
	const worktree = process.env.T12_WORKTREE ?? "";
	const roleKind = process.env.T12_ROLE_KIND ?? "";
	const cage = loadCage(process.env.T12_CAGE_EXEC);
	if (cage !== null && "error" in cage) {
		process.stdout.write(`${JSON.stringify(deny(`T12_CAGE_EXEC is unusable (${cage.error}); all tools refused`))}\n`);
		return;
	}
	const out = await answerAgyHook(input, policy, worktree, roleKind, cage, process.env.T12_DOCS ?? "");
	process.stdout.write(`${JSON.stringify(out)}\n`);
}

if (import.meta.main) {
	await runCli();
}
