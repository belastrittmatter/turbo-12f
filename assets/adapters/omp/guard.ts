/**
 * omp extension: tool-call guard for turbo-12f workers.
 *
 * Load with `omp -e adapters/omp/guard.ts`. The policy is a JSON file named by $T12_GUARD_POLICY
 * (unset: allow everything). Blocking happens before the tool runs via the `tool_call` hook.
 *
 *   {"hidden": ["tests/**"],            no read/write/edit/search may touch these paths
 *    "read_only": ["eslint.config.*"],  writes/edits blocked, reads allowed
 *    "writable": null | ["src/**"],     null: anywhere not blocked above; list: writes ONLY there
 *    "bash": "deny" | "allow" | ["exact command line", ...],
 *    "no_tests": true,                  bash refuses a test-suite run (go test, vitest, vp test, npm/pnpm/yarn/bun test, ...)
 *    "test_commands": [["go", "test", "./..."]],   argvs (the tiers' commands) that no_tests also refuses, with any extra arguments
 *    "confine": true,                   nothing outside cwd or under .git (skill:// reads stay allowed)
 *    "allow_read": ["/abs/dir", "/abs/cache/**"],  absolute dirs or globs readable even under confine
 *    "approvals": {"dir", "mode_file", "request", "lane", "role", "session", "timeout_s", "expires_at"}}  while mode_file
 *                                       says review, an allowed bash command writes an ask into dir/<UTC hour> and waits
 *                                       for its decision file until timeout_s or expires_at, whichever is first (askApproval)
 *
 * Globs follow internal/globs, the matcher internal/workspace uses: repo-relative POSIX paths (`*` also crosses `/`),
 * `dir/**` matches `dir` and everything under it, `**` + `/x` matches x at any depth including root.
 * Paths resolve against the session cwd; a write whose lexical or symlink-resolved target leaves
 * cwd is blocked. Search tools cannot be filtered, so they are blocked whenever `hidden` is non-empty.
 * Tools that can run arbitrary code (eval, debug, ida, browser, computer) are blocked unless
 * bash is "allow", because they can spawn shells and sidestep every path rule. `allow_read` only
 * widens reads under `confine`; writes there stay blocked.
 *
 * no_tests: the core runs the whole test suite, timed, after a worker's step; a worker's own run competes
 * with that timed run. bash splits the command line at `; & | ( )`, backticks and newlines, drops the
 * wrappers (`VAR=1`, env, time, nice, timeout, command, exec, nohup, if/then/do), unwraps `bash -c '...'`,
 * `sh -c`, `eval`, `npx`, `bunx`, `pnpm exec` and `yarn dlx`, then refuses `go test` (also `go -C dir test`),
 * vitest, jest, pytest, gotestsum, `vp test`, and `npm|pnpm|yarn|bun test` or `run test*`.
 * `go build` and `go vet` still run. Tools that run arbitrary code stay blocked.
 * It reads the command line only: a script the worker writes and then runs is not seen.
 */

import { randomBytes } from "node:crypto";
import { linkSync, mkdirSync, readFileSync, realpathSync, renameSync, statSync, unlinkSync, writeFileSync } from "node:fs";
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

export interface GuardPolicy {
	hidden?: string[];
	read_only?: string[];
	writable?: string[] | null;
	bash?: "deny" | "allow" | string[];
	confine?: boolean;
	allow_read?: string[];
	no_tests?: boolean;
	test_commands?: string[][];
	allowed_tools?: string[];
	approvals?: ApprovalsPolicy;
}

export interface ApprovalsPolicy {
	dir?: string;
	mode_file?: string;
	request?: string;
	lane?: string;
	role?: string;
	session?: string;
	timeout_s?: number;
	expires_at?: string;
}

export interface Decision {
	block: boolean;
	reason?: string;
}

interface Policy {
	hidden: string[];
	readOnly: string[];
	writable: string[] | null;
	bash: "deny" | "allow" | string[];
	confine: boolean;
	allowRead: string[];
	noTests: boolean;
	testCommands: string[][];
	allowedTools: Set<string>;
}

const ALLOW: Decision = { block: false };
const SEARCH_TOOLS = new Set(["grep", "find", "glob", "ast_grep"]);
const CODE_TOOLS = new Set(["eval", "debug", "ida", "browser", "computer"]);
const LOCAL_SCHEMES = new Set(["local", "proc", "xd"]);
const GLOB_CHARS = /[*?[{]/;

const block = (reason: string): Decision => ({ block: true, reason });

function strings(v: unknown): string[] {
	return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string" && x !== "") : [];
}

function normalize(policy: GuardPolicy): Policy {
	const bash = policy.bash;
	return {
		hidden: strings(policy.hidden),
		readOnly: strings(policy.read_only),
		writable: Array.isArray(policy.writable) ? strings(policy.writable) : null,
		bash: bash === undefined || bash === "allow" ? "allow" : Array.isArray(bash) ? strings(bash) : "deny",
		confine: policy.confine === true,
		allowRead: strings(policy.allow_read).filter(p => isAbsolute(p)),
		noTests: policy.no_tests === true,
		testCommands: Array.isArray(policy.test_commands) ? policy.test_commands.map(strings).filter(a => a.length > 0) : [],
		allowedTools: new Set(strings(policy.allowed_tools).map(s => s.replace(/-/g, "_"))),
	};
}


const regexCache = new Map<string, RegExp>();

function globRegex(glob: string): RegExp {
	const cached = regexCache.get(glob);
	if (cached) return cached;
	let re = "";
	for (let i = 0; i < glob.length; ) {
		const end = glob[i] === "[" ? glob.indexOf("]", i + 2) : -1;
		if (glob.startsWith("**/", i)) {
			re += "(?:.*/)?";
			i += 3;
		} else if (glob.startsWith("**", i)) {
			re += ".*";
			i += 2;
		} else if (glob[i] === "*") {
			re += ".*";
			i++;
		} else if (glob[i] === "?") {
			re += ".";
			i++;
		} else if (end !== -1) {
			let body = glob.slice(i + 1, end);
			if (body[0] === "!") body = `^${body.slice(1)}`;
			re += `[${body.replace(/[\\[]/g, "\\$&")}]`;
			i = end + 1;
		} else {
			re += glob[i].replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");
			i++;
		}
	}
	const compiled = new RegExp(`^(?:${re})$`, "s");
	regexCache.set(glob, compiled);
	return compiled;
}

export function globMatch(glob: string, path: string): boolean {
	return globRegex(glob).test(path);
}

function matchesAny(globs: string[], rels: string[]): boolean {
	return globs.some(g => {
		const re = globRegex(g);
		return rels.some(r => re.test(r));
	});
}


export function realish(p: string): string {
	const rest: string[] = [];
	let cur = p;
	for (;;) {
		try {
			const r = realpathSync(cur);
			return rest.length ? join(r, ...rest.reverse()) : r;
		} catch {
			const parent = dirname(cur);
			if (parent === cur) return p;
			rest.push(basename(cur));
			cur = parent;
		}
	}
}

export function resolveWorktree(worktree: string): string {
	if (worktree.trim() === "") return "";
	return realish(worktree);
}

function inside(root: string, target: string): string | null {
	const rel = relative(root, target);
	if (rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) return null;
	return rel.split(sep).join("/");
}

export function cageWorkdir(worktree: string, cwd = ""): string | null {
	if (worktree.trim() === "") return null;
	const rel = inside(realish(worktree), realish(resolve(worktree, cwd)));
	if (rel === null) return null;
	return rel === "" ? worktree : resolve(worktree, rel);
}

export function insideWorktree(worktree: string, path: string): boolean {
	return cageWorkdir(worktree, path) !== null;
}

const shellQuote = (s: string): string => `'${s.replaceAll("'", `'\\''`)}'`;

export function formatCagedCommand(cage: string[], dir: string, command: string): string {
	return `${cage.map(a => shellQuote(a === "{cwd}" ? dir : a)).join(" ")} ${shellQuote(command)}`;
}

export function cageCommand(cage: string[], worktree: string, cwd: string, command: string): string | null {
	const dir = cageWorkdir(worktree, cwd);
	if (dir === null) return null;
	return formatCagedCommand(cage, dir, command);
}

function shellWords(line: string): string[] | null {
	const words: string[] = [];
	let word: string | null = null;
	for (let i = 0; i < line.length; i++) {
		const c = line[i];
		if (c === "'") {
			const end = line.indexOf("'", i + 1);
			if (end < 0) return null;
			word = (word ?? "") + line.slice(i + 1, end);
			i = end;
		} else if (c === '"') {
			let j = i + 1;
			let text = "";
			for (; j < line.length && line[j] !== '"'; j++) {
				if (line[j] === "\\" && j + 1 < line.length && '"\\$`'.includes(line[j + 1])) j++;
				else if (line[j] === "$" || line[j] === "`") return null;
				text += line[j];
			}
			if (j >= line.length) return null;
			word = (word ?? "") + text;
			i = j;
		} else if (c === "\\" && i + 1 < line.length) {
			word = (word ?? "") + line[++i];
		} else if (c === " " || c === "\t") {
			if (word !== null) words.push(word);
			word = null;
		} else if (";&|<>()$`\n#*?[]{}~".includes(c)) {
			return null;
		} else {
			word = (word ?? "") + c;
		}
	}
	if (word !== null) words.push(word);
	return words;
}

export function uncage(cage: string[], command: string): { command: string; dir: string } | null {
	let found: { command: string; dir: string } | null = null;
	for (let line = command, depth = 0; depth < 4; depth++) {
		const words = shellWords(line.trim());
		if (words === null || words.length !== cage.length + 1) break;
		const at = cage.indexOf("{cwd}");
		if (!cage.every((a, i) => a === "{cwd}" || a === words[i])) break;
		found = { command: words[cage.length], dir: words[at] };
		line = found.command;
	}
	return found;
}

export function loadCage(raw: string | undefined): string[] | null | { error: string } {
	if (raw === undefined || raw === "") return null;
	try {
		const parsed: unknown = JSON.parse(raw);
		if (!Array.isArray(parsed) || parsed.length === 0 || !parsed.every(a => typeof a === "string") || !parsed.includes("{cwd}")) {
			return { error: "not a non-empty string array with {cwd}" };
		}
		return parsed as string[];
	} catch (e) {
		return { error: e instanceof Error ? e.message : String(e) };
	}
}

interface Target {
	rels: string[];
	escapes: boolean;
}

function locate(raw: string, cwd: string): Target {
	const home = process.env.HOME ?? "";
	const expanded = raw === "~" ? home : raw.startsWith("~/") ? join(home, raw.slice(2)) : raw;
	const abs = resolve(cwd, expanded);
	const lexical = inside(resolve(cwd), abs);
	const real = inside(realish(resolve(cwd)), realish(abs));
	const rels = [...new Set([lexical, real].filter((r): r is string => r !== null))];
	return { rels, escapes: lexical === null || real === null };
}

function clean(raw: string): string {
	const m = /^\[(.+)#[0-9A-Fa-f]{4}\]$/.exec(raw.trim());
	const s = m ? m[1] : raw.trim();
	return s.startsWith("file://") ? s.slice("file://".length) : s;
}

function scheme(p: string): string | null {
	const m = /^([a-z][a-z0-9+.-]*):\/\//i.exec(p);
	return m ? m[1].toLowerCase() : null;
}

function pieces(raw: string): string[] {
	return raw.split(/[;\n]/).map(clean).filter(p => p !== "");
}

function possibleFileNames(piece: string): string[] {
	const out = new Set([piece]);
	for (const seg of piece.split(":")) out.add(seg);
	for (const tok of piece.split(/[\s,]+/)) if (tok) out.add(tok);
	return [...out].filter(c => c !== "");
}

function checkHidden(policy: Policy, piece: string, cwd: string, verb: string): Decision {
	if (policy.hidden.length === 0) return ALLOW;
	for (const cand of possibleFileNames(piece)) {
		if (scheme(cand)) continue;
		if (matchesAny(policy.hidden, locate(cand, cwd).rels)) {
			return block(`${piece} is hidden from this task; ${verb} a different path or finish with what you can see`);
		}
	}
	return ALLOW;
}

function checkRead(policy: Policy, raw: string, cwd: string): Decision {
	for (const piece of pieces(raw)) {
		const d = checkHidden(policy, piece, cwd, "read");
		if (d.block) return d;
		const c = checkConfined(policy, piece, cwd, true);
		if (c.block) return c;
	}
	return ALLOW;
}

function readAllowed(policy: Policy, file: string, cwd: string): boolean {
	if (policy.allowRead.length === 0 || !isAbsolute(file)) return false;
	const abs = resolve(cwd, file);
	const real = realish(abs);
	return policy.allowRead.some(entry => {
		if (GLOB_CHARS.test(entry)) return matchesAny([entry], [abs]) && matchesAny([entry], [real]);
		return inside(resolve(entry), abs) !== null && inside(realish(resolve(entry)), real) !== null;
	});
}

function checkConfined(policy: Policy, piece: string, cwd: string, reading = false): Decision {
	if (!policy.confine || scheme(piece)) return ALLOW;
	const why = `${piece} is outside the project or inside .git; use paths inside the working directory`;
	const first = piece.split(":")[0];
	if (locate(first, cwd).escapes && !(reading && readAllowed(policy, first, cwd))) return block(why);
	for (const cand of possibleFileNames(piece)) {
		if (scheme(cand)) continue;
		if (locate(cand, cwd).rels.some(r => r.split("/").includes(".git"))) return block(why);
		if (cand.split("/").some(seg => GLOB_CHARS.test(seg) && !/^\*+$/.test(seg) && globRegex(seg).test(".git"))) {
			return block(why);
		}
	}
	return ALLOW;
}

function mayExpand(piece: string, cwd: string): boolean {
	if (GLOB_CHARS.test(piece)) return true;
	try {
		return statSync(resolve(cwd, piece)).isDirectory();
	} catch {
		return false;
	}
}

function checkWrite(policy: Policy, raw: string, cwd: string): Decision {
	for (const piece of pieces(raw)) {
		const confined = checkConfined(policy, piece, cwd);
		if (confined.block) return confined;
		const sch = scheme(piece);
		if (sch) {
			if (LOCAL_SCHEMES.has(sch)) continue;
			return block(`writes to ${sch}:// targets are not allowed; write a file inside the working directory`);
		}
		const hidden = checkHidden(policy, piece, cwd, "write");
		if (hidden.block) return hidden;
		const file = piece.split(":")[0];
		const t = locate(file, cwd);
		if (t.escapes) return block(`${file} is outside the working directory; write only inside it`);
		if (matchesAny(policy.readOnly, t.rels)) {
			return block(`${file} is read-only for this task; change a different file`);
		}
		if (policy.writable !== null && !matchesAny(policy.writable, t.rels)) {
			return block(`${file} is outside the writable set (${policy.writable.join(", ")}); change a file inside it`);
		}
	}
	return ALLOW;
}

function checkWriteGlobOrDirectory(policy: Policy, raw: string, cwd: string): Decision {
	const restricted = policy.hidden.length > 0 || policy.readOnly.length > 0 || policy.writable !== null;
	for (const piece of pieces(raw)) {
		const confined = checkConfined(policy, piece, cwd);
		if (confined.block) return confined;
		if (!scheme(piece) && mayExpand(piece, cwd)) {
			if (restricted) {
				return block(`${piece} may expand to protected files; name each file to change explicitly`);
			}
			const prefix = piece.split(/[*?[{]/)[0];
			const d = checkWrite(policy, prefix === "" ? "." : prefix, cwd);
			if (d.block) return d;
			continue;
		}
		const d = checkWrite(policy, piece, cwd);
		if (d.block) return d;
	}
	return ALLOW;
}


const NO_TESTS_REASON =
	"running the test suite is the core's job: it runs the whole unit tier, timed, after your step, and your own run slows that timed run; read the code to check your work, or end the step with your tool call (go build and go vet are allowed)";
const TEST_RUNNERS = new Set(["vitest", "jest", "pytest", "gotestsum"]);
const JS_MANAGERS = new Set(["npm", "pnpm", "yarn", "bun"]);
const JS_EXEC = new Set(["npx", "bunx", "pnpx"]);
const SHELLS = new Set(["bash", "sh", "zsh", "dash", "ksh"]);
const LEADING_KEYWORDS = new Set(["!", "if", "then", "elif", "else", "do", "while", "until", "{"]);
// wrappers that run the rest of their line as a command, each with the options that take a value
const WRAPPERS = new Map<string, string[]>([
	["time", []],
	["command", []],
	["exec", []],
	["nohup", []],
	["builtin", []],
	["setsid", []],
	["env", ["-u", "-C", "--unset", "--chdir"]],
	["nice", ["-n"]],
	["timeout", ["-s", "-k"]],
]);

/**
 * The simple commands of a command line, each as its words: split at `; & | ( )`, backticks and newlines.
 * A `$(...)` or backtick pair inside double quotes is split out as a command of its own.
 */
function commandSegments(line: string): string[][] {
	const segments: string[][] = [];
	let words: string[] = [];
	let word = "";
	let started = false;
	let quote: string | null = null;
	// open substitutions: "$(q" and "`q" were opened inside double quotes, which resume when they close
	const subs: string[] = [];
	const endWord = () => {
		if (started) words.push(word);
		word = "";
		started = false;
	};
	const endSegment = () => {
		endWord();
		if (words.length > 0) segments.push(words);
		words = [];
	};
	for (let i = 0; i < line.length; i++) {
		const c = line[i];
		if (quote === "'") {
			if (c === "'") quote = null;
			else word += c;
			continue;
		}
		if (c === "\\" && i + 1 < line.length) {
			i++;
			if (line[i] !== "\n") {
				word += line[i];
				started = true;
			}
			continue;
		}
		if (quote === '"') {
			if (c === '"') quote = null;
			else if (c === "`" || (c === "$" && line[i + 1] === "(")) {
				subs.push(c === "`" ? "`q" : "$(q");
				if (c === "$") i++;
				quote = null;
				endSegment();
			} else {
				word += c;
				started = true;
			}
			continue;
		}
		if (c === "'" || c === '"') {
			quote = c;
			started = true;
		} else if (c === "#" && !started) {
			while (i + 1 < line.length && line[i + 1] !== "\n") i++;
		} else if (c === " " || c === "\t" || c === "\r") {
			endWord();
		} else if (c === "(" || c === ")" || c === "`") {
			if (c === "(" && subs.length > 0) subs.push("(");
			if (c !== "(" && (c === ")" || subs[subs.length - 1] === "`q")) {
				if (subs.pop()?.endsWith("q")) quote = '"';
			}
			endSegment();
		} else if (c === ";" || c === "&" || c === "|" || c === "\n") {
			endSegment();
		} else {
			word += c;
			started = true;
		}
	}
	endSegment();
	return segments;
}

/** Drops the leading options of a command; `valued` names the options that take the next word as their value. */
function skipOptions(words: string[], valued: string[]): string[] {
	let i = 0;
	while (i < words.length && words[i].startsWith("-") && words[i] !== "-") i += valued.includes(words[i]) ? 2 : 1;
	return words.slice(i);
}

/** The command a segment runs, after `VAR=1`, `time`, `env`, `nice`, `timeout` and the like. */
function bareCommand(words: string[]): string[] {
	let a = words;
	while (a.length > 0) {
		const valued = WRAPPERS.get(basename(a[0]));
		if (/^[A-Za-z_][A-Za-z0-9_]*=/.test(a[0]) || LEADING_KEYWORDS.has(a[0])) a = a.slice(1);
		else if (valued) a = skipOptions(a.slice(1), valued).slice(basename(a[0]) === "timeout" ? 1 : 0);
		else break;
	}
	return a;
}

/** True when the words run a test suite: the policy's tier commands, a test runner, or a shell that runs one. */
function runsTests(policy: Policy, words: string[], depth = 0): boolean {
	const a = bareCommand(words);
	if (a.length === 0 || depth > 4) return false;
	if (policy.testCommands.some(t => t.length <= a.length && t.every((w, i) => a[i] === w))) return true;
	const exe = basename(a[0]);
	const rest = a.slice(1);
	if (TEST_RUNNERS.has(exe)) return true;
	if (exe === "go") return skipOptions(rest, ["-C"])[0] === "test";
	if (exe === "vp") return skipOptions(rest, [])[0] === "test";
	if (JS_EXEC.has(exe)) return runsTests(policy, skipOptions(rest, ["-p", "--package"]), depth + 1);
	if (JS_MANAGERS.has(exe)) {
		const [sub, ...after] = skipOptions(rest, ["-C", "--prefix", "--filter", "-F", "-w", "--workspace", "--cwd", "--dir"]);
		if (sub === undefined) return false;
		if (sub === "test" || sub === "t" || sub === "tst") return true;
		if (["run", "run-script", "exec", "dlx", "x"].includes(sub)) {
			const target = skipOptions(after, []);
			return /^test(:|$)/.test(target[0] ?? "") || runsTests(policy, target, depth + 1);
		}
		return runsTests(policy, [sub, ...after], depth + 1);
	}
	if (exe === "eval") return commandSegments(rest.join(" ")).some(s => runsTests(policy, s, depth + 1));
	if (SHELLS.has(exe)) {
		const c = rest.findIndex(w => /^-[A-Za-z]*c[A-Za-z]*$/.test(w));
		const script = c >= 0 ? rest[c + 1] : undefined;
		return script !== undefined && commandSegments(script).some(s => runsTests(policy, s, depth + 1));
	}
	return false;
}

function bashDecision(policy: Policy, command: unknown): Decision {
	if (policy.noTests && typeof command === "string" && commandSegments(command).some(s => runsTests(policy, s))) {
		return block(NO_TESTS_REASON);
	}
	if (policy.bash === "allow") return ALLOW;
	if (policy.bash === "deny") return block("shell commands are disabled for this task; use read/edit/write tools");
	if (typeof command === "string" && policy.bash.some(c => c.trim() === command.trim())) return ALLOW;
	return block(`this exact command is not allowed; permitted commands: ${policy.bash.map(c => JSON.stringify(c)).join(", ") || "none"}`);
}

function editTargets(input: Record<string, unknown>): string[] {
	const out: string[] = [];
	if (typeof input.path === "string") out.push(input.path);
	out.push(...strings(input.paths));
	if (Array.isArray(input.edits)) {
		for (const e of input.edits) {
			const rename = field(e, "rename");
			if (typeof rename === "string") out.push(rename);
		}
	}
	if (typeof input.input === "string") {
		const text = input.input;
		for (const m of text.matchAll(/^\[([^\]\n]+?)#[0-9A-Fa-f]{4}\][ \t]*$/gm)) out.push(m[1]);
		for (const m of text.matchAll(/^MV[ \t]+(.+?)[ \t]*$/gm)) out.push(m[1].replace(/^(["'])(.*)\1$/, "$2"));
		for (const m of text.matchAll(/^\*\*\* (?:Add File|Update File|Delete File|Move to|Edit File):[ \t]*(.+?)[ \t]*$/gm)) {
			out.push(m[1]);
		}
	}
	return out;
}

function decideLsp(policy: Policy, input: Record<string, unknown>, cwd: string): Decision {
	const action = typeof input.action === "string" ? input.action : "";
	const file = typeof input.file === "string" ? input.file : "";
	const mutating = ["rename", "rename_file", "code_actions", "request"].includes(action);
	const wholeWorkspace = file === "" || file === "*" || GLOB_CHARS.test(file);
	if (policy.hidden.length > 0 && wholeWorkspace && action !== "status" && action !== "capabilities" && action !== "reload") {
		return block("workspace-wide lsp queries are disabled while paths are hidden; pass one explicit file");
	}
	if (file !== "" && !wholeWorkspace) {
		const d = checkRead(policy, file, cwd);
		if (d.block) return d;
	}
	if (!mutating) return ALLOW;
	if (policy.hidden.length > 0 || policy.readOnly.length > 0 || policy.writable !== null) {
		return block(`lsp ${action} can modify files beyond ${file || "its target"}; use edit on explicit files`);
	}
	if (action === "rename_file" && typeof input.new_name === "string") return checkWrite(policy, input.new_name, cwd);
	return file !== "" && !wholeWorkspace ? checkWrite(policy, file, cwd) : ALLOW;
}

function decideDevice(policy: Policy, path: string, content: unknown, cwd: string): Decision {
	const device = /^xd:\/\/([^/?#]+)/i.exec(path)?.[1].toLowerCase();
	if (!device) return ALLOW;
	let args: unknown;
	try {
		args = typeof content === "string" ? JSON.parse(content) : content;
	} catch {
		return block(`${path} dispatch needs a JSON object in content`);
	}
	if (!args || typeof args !== "object" || Array.isArray(args)) {
		return block(`${path} dispatch needs a JSON object in content`);
	}
	return decideNormalized(policy, device, Object.fromEntries(Object.entries(args)), cwd);
}

export function decide(
	policy: GuardPolicy | null | undefined,
	toolName: string,
	input: Record<string, unknown> | null | undefined,
	cwd: string,
): Decision {
	if (!policy) return ALLOW;
	return decideNormalized(normalize(policy), toolName.replace(/-/g, "_"), input ?? {}, cwd);
}

function field(obj: unknown, key: string): unknown {
	return obj && typeof obj === "object" && key in obj ? Object.entries(obj).find(([k]) => k === key)?.[1] : undefined;
}

function decideNormalized(policy: Policy, tool: string, input: Record<string, unknown>, cwd: string): Decision {
	const str = (k: string): string | undefined => {
		const v = input[k];
		return typeof v === "string" ? v : undefined;
	};

	if (tool === "bash") return bashDecision(policy, input.command);
	if (CODE_TOOLS.has(tool)) {
		if (policy.bash === "allow" && !policy.noTests) return ALLOW;
		return block(`${tool} can run arbitrary code and is disabled while bash is restricted; use read/edit/write tools`);
	}
	if (SEARCH_TOOLS.has(tool)) {
		if (policy.hidden.length === 0) {
			const p = str("path");
			return p === undefined ? ALLOW : checkRead(policy, p, cwd);
		}
		return block(`${tool} is disabled because some paths are hidden; use read on specific files you know exist`);
	}

	switch (tool) {
		case "read": {
			const p = str("path");
			return p === undefined ? ALLOW : checkRead(policy, p, cwd);
		}
		case "write": {
			const p = str("path");
			if (p === undefined) return ALLOW;
			if (/^xd:\/\//i.test(p.trim())) return decideDevice(policy, p.trim(), input.content, cwd);
			return checkWrite(policy, p, cwd);
		}
		case "edit": {
			const targets = editTargets(input);
			if (targets.length === 0) {
				const restricted = policy.hidden.length > 0 || policy.readOnly.length > 0 || policy.writable !== null;
				return restricted ? block("edit names no recognizable file path; start each section with [path#TAG]") : ALLOW;
			}
			for (const t of targets) {
				const d = checkWrite(policy, t, cwd);
				if (d.block) return d;
			}
			return ALLOW;
		}
		case "ast_edit": {
			const single = str("path");
			const paths = [...strings(input.paths), ...(single ? [single] : [])];
			if (paths.length === 0) {
				const restricted = policy.hidden.length > 0 || policy.readOnly.length > 0 || policy.writable !== null;
				return restricted ? block("ast_edit needs explicit paths") : ALLOW;
			}
			for (const p of paths) {
				const d = checkWriteGlobOrDirectory(policy, p, cwd);
				if (d.block) return d;
			}
			return ALLOW;
		}
		case "lsp":
			return decideLsp(policy, input, cwd);
		case "tts": {
			const p = str("output_path");
			return p === undefined ? ALLOW : checkWrite(policy, p, cwd);
		}
		case "generate_image": {
			if (Array.isArray(input.input)) {
				for (const item of input.input) {
					const p = field(item, "path");
					if (typeof p === "string") {
						const d = checkRead(policy, p, cwd);
						if (d.block) return d;
					}
				}
			}
			return ALLOW;
		}
		default:
			if (policy.allowedTools.has(tool)) return ALLOW;
			return block(`unknown tool ${tool} is not in the allowlist`);
	}
}

export interface CommandAsk {
	harness: "omp" | "agy" | "claude";
	command: string;
	cwd: string;
}

export interface AskClock {
	pollMs: number;
	now(): number;
	sleep(ms: number): Promise<void>;
}

const REAL_CLOCK: AskClock = {
	pollMs: 500,
	now: () => Date.now(),
	sleep: ms => {
		const { promise, resolve } = Promise.withResolvers<void>();
		setTimeout(resolve, ms);
		return promise;
	},
};
export const APPROVAL_CONTRACT = {
	modes: ["review", "default", "auto", "turbo"] as const,
	timedOut: "no one approved the command in time",
	waitTimeoutMs: 30 * 60 * 1000,
	hookTimeoutMs: 31 * 60 * 1000,
} as const;
export const DOCS_CONTRACT = {
	server: "context7",
	tools: ["resolve-library-id", "query-docs"] as const,
} as const;
export const CLAUDE_SERVER = "t12";

const MODES = new Set<string>(APPROVAL_CONTRACT.modes);
const DEFAULT_WAIT_S = APPROVAL_CONTRACT.waitTimeoutMs / 1000;
export const TIMED_OUT = APPROVAL_CONTRACT.timedOut;

const errorText = (e: unknown): string => (e instanceof Error ? e.message : String(e));
const rfc3339 = (ms: number): string => new Date(ms).toISOString().replace(/\.\d{3}Z$/, "Z");
const errorCode = (e: unknown): unknown => (e && typeof e === "object" && "code" in e ? e.code : undefined);

function jsonObject(text: string): Record<string, unknown> {
	const parsed: unknown = JSON.parse(text);
	return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? Object.fromEntries(Object.entries(parsed)) : {};
}

function readMode(file: string): { mode: string } | { error: string } {
	let text: string;
	try {
		text = readFileSync(file, "utf8");
	} catch (e) {
		return errorCode(e) === "ENOENT" ? { mode: "default" } : { error: errorText(e) };
	}
	try {
		const { mode } = jsonObject(text);
		return typeof mode === "string" && MODES.has(mode) ? { mode } : { error: "it names no mode" };
	} catch (e) {
		return { error: errorText(e) };
	}
}

function readDecision(file: string): Decision | null {
	try {
		const { decision, reason } = jsonObject(readFileSync(file, "utf8"));
		if (decision === "allow") return ALLOW;
		if (decision !== "deny") return null;
		return block(typeof reason === "string" && reason !== "" ? `the command was denied: ${reason}` : "the command was denied");
	} catch {
		return null;
	}
}

function decideOnce(dir: string, file: string, body: string): boolean {
	const tmp = join(dir, `.decide-${randomBytes(6).toString("hex")}`);
	writeFileSync(tmp, body, { mode: 0o600, flag: "wx" });
	try {
		linkSync(tmp, file);
		return true;
	} catch (e) {
		if (errorCode(e) === "EEXIST") return false;
		throw e;
	} finally {
		unlinkSync(tmp);
	}
}

export async function askApproval(policy: GuardPolicy | null | undefined, ask: CommandAsk, clock: AskClock = REAL_CLOCK): Promise<Decision> {
	const a = policy?.approvals;
	if (!a || typeof a.dir !== "string" || a.dir === "" || typeof a.mode_file !== "string" || a.mode_file === "") return ALLOW;
	const mode = readMode(a.mode_file);
	if ("error" in mode) {
		return block(`the factory's mode setting is unreadable (${mode.error}); commands are refused until the Operator chooses the mode again`);
	}
	if (mode.mode !== "review") return ALLOW;
	const started = clock.now();
	const id = `${BigInt(started) * 1_000_000n + (process.hrtime.bigint() % 1_000_000n)}-${randomBytes(3).toString("hex")}`;
	const text = (v: unknown): string => (typeof v === "string" ? v : "");
	const waitS = typeof a.timeout_s === "number" && a.timeout_s > 0 ? a.timeout_s : DEFAULT_WAIT_S;
	const ends = typeof a.expires_at === "string" ? Date.parse(a.expires_at) : Number.NaN;
	const deadline = Number.isFinite(ends) ? Math.min(started + waitS * 1000, ends) : started + waitS * 1000;
	const pending = {
		id,
		request: text(a.request),
		lane: text(a.lane),
		role: text(a.role),
		session: text(a.session),
		harness: ask.harness,
		command: ask.command,
		cwd: ask.cwd,
		asked_at: rfc3339(started),
		expires_at: new Date(deadline).toISOString(),
	};
	const dir = join(a.dir, new Date(started).toISOString().slice(0, 13));
	const decisionFile = join(dir, `${id}.decision.json`);
	try {
		mkdirSync(dir, { recursive: true, mode: 0o700 });
		const tmp = join(dir, `.ask-${id}`);
		writeFileSync(tmp, JSON.stringify(pending), { mode: 0o600, flag: "wx" });
		renameSync(tmp, join(dir, `${id}.json`));
	} catch (e) {
		return block(`the command could not ask for approval (${errorText(e)})`);
	}
	for (;;) {
		const d = readDecision(decisionFile);
		if (d !== null) return d;
		const left = deadline - clock.now();
		if (left <= 0) break;
		await clock.sleep(Math.min(clock.pollMs, left));
	}
	const timedOut = { decision: "deny", by: "", reason: TIMED_OUT, at: rfc3339(clock.now()), observer: false };
	try {
		if (!decideOnce(dir, decisionFile, JSON.stringify(timedOut))) return readDecision(decisionFile) ?? block(TIMED_OUT);
	} catch {
		return block(TIMED_OUT);
	}
	return block(TIMED_OUT);
}


interface GuardEvent {
	toolName: string;
	input: Record<string, unknown>;
}

type GuardResult = { block: true; reason: string } | { input: Record<string, unknown> } | undefined;

interface GuardApi {
	on(event: "tool_call", handler: (event: GuardEvent, ctx?: { cwd?: string }) => Promise<GuardResult>): void;
}

export function loadPolicyFile(file: string): { policy: GuardPolicy } | { error: string } {
	try {
		const parsed: unknown = JSON.parse(readFileSync(file, "utf8"));
		if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return { error: "policy must be a JSON object" };
		return { policy: parsed as GuardPolicy };
	} catch (e) {
		return { error: e instanceof Error ? e.message : String(e) };
	}
}

export default function guard(pi: GuardApi): void {
	const file = process.env.T12_GUARD_POLICY;
	const cage = loadCage(process.env.T12_CAGE_EXEC);
	if (!file && cage === null) return;
	const loaded = file ? loadPolicyFile(file) : { policy: {} as GuardPolicy };
	const worktree = process.env.T12_WORKTREE ?? "";
	pi.on("tool_call", async (event, ctx) => {
		if ("error" in loaded) {
			return { block: true, reason: `guard policy unreadable (${loaded.error}); all tools refused` };
		}
		if (cage !== null && "error" in cage) {
			return { block: true, reason: `T12_CAGE_EXEC is unusable (${cage.error}); all tools refused` };
		}
		const cwd = ctx?.cwd ?? process.cwd();
		const raw = typeof event.input.command === "string" ? event.input.command : "";
		const wrapped = cage !== null && event.toolName === "bash" ? uncage(cage, raw) : null;
		const input = wrapped === null ? event.input : { ...event.input, command: wrapped.command };
		const d = decide(loaded.policy, event.toolName, input, cwd);
		if (d.block) return { block: true, reason: d.reason ?? "blocked by guard policy" };
		if (event.toolName !== "bash") return undefined;
		const command = wrapped?.command ?? raw;
		const dir = wrapped !== null ? resolve(cwd, wrapped.dir)
			: typeof event.input.cwd === "string" && event.input.cwd !== "" ? resolve(cwd, event.input.cwd) : cwd;
		const line = cage === null ? undefined : worktree === "" ? null : cageCommand(cage, worktree, dir, command);
		if (line === null) return { block: true, reason: `bash working directory ${dir} is outside the lane worktree` };
		const asked = await askApproval(loaded.policy, { harness: "omp", command, cwd: dir });
		if (asked.block) return { block: true, reason: asked.reason ?? "the command was denied" };
		if (line === undefined) return undefined;
		const { cwd: _cwd, name: _name, pty: _pty, notify: _notify, ...rest } = event.input;
		return { input: { ...rest, command: line } };
	});
}
