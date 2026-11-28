// Feeds guard policy files, as the runner writes them, to the real guard extension and prints what
// it decides. Input (stdin): {"cwd": "...", "cases": [{"name", "policy": "<file>", "tool", "input"}]}.
// Output: [{"name", "block", "reason"}]. The extension is registered the way omp does, with
// T12_GUARD_POLICY naming the file, and the handler it registers is called with the tool call.
import guard from "../../../../assets/adapters/omp/guard.ts";

type Handler = (event: { toolName: string; input: Record<string, unknown> }, ctx?: { cwd?: string }) => Promise<
	{ block: true; reason: string } | undefined
>;

const request = JSON.parse(await Bun.stdin.text());
const out = [];
for (const c of request.cases) {
	process.env.T12_GUARD_POLICY = c.policy;
	let handler: Handler | undefined;
	guard({ on: (_event: string, h: Handler) => (handler = h) } as never);
	const decision = await handler!({ toolName: c.tool, input: c.input }, { cwd: request.cwd });
	out.push({ name: c.name, block: decision?.block === true, reason: decision?.reason ?? "" });
}
console.log(JSON.stringify(out));
