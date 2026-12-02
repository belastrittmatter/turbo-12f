export const pageRoutes = ["/"] as const

export type PagePath = (typeof pageRoutes)[number]

function segments(path: string): string[] {
  return path.split("/").filter((s) => s !== "")
}

export function matchesRoute(pattern: string, path: string): boolean {
  const want = segments(pattern)
  const got = segments(path)
  if (want.length !== got.length) return false
  return want.every((w, i) => w.startsWith(":") ? got[i] !== "" : w === got[i])
}

export function isPageRoute(path: string): boolean {
  return pageRoutes.some((pattern) => matchesRoute(pattern, path))
}
