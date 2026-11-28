package factory

import "embed"

//go:embed prompts skills strategist codereview deslop adapters/omp/guard.ts adapters/agy/guard-hook.ts adapters/claude/guard-hook.ts
var Files embed.FS
