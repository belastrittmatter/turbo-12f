export function para(x: number, y: number, w: number, h: number, slant = 0.5): string {
  const dx = h * slant
  return `${x + dx},${y} ${x + w},${y} ${x + w - dx},${y + h} ${x},${y + h}`
}
