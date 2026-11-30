const MAX_BYTES = 5 << 20
const PIN = "#2563eb"

const encodings: [type: string, quality?: number][] = [["image/png"], ["image/webp", 0.9], ["image/jpeg", 0.8]]
const extension: Record<string, string> = { "image/png": "png", "image/webp": "webp", "image/jpeg": "jpg" }

function toBlob(canvas: HTMLCanvasElement, type: string, quality?: number): Promise<Blob | null> {
  const { promise, resolve } = Promise.withResolvers<Blob | null>()
  canvas.toBlob(resolve, type, quality)
  return promise
}

/**
 * The screenshot with its comments drawn on it as numbered pins, as a file a ticket can carry (at most 5 MB, so a very
 * tall page may be saved as WebP or JPEG). Null when the screenshot cannot be read or does not fit.
 */
export async function annotatedShot(src: string, pins: { n: number; x: number; y: number }[], name: string): Promise<File | null> {
  try {
    const res = await fetch(src, { credentials: "same-origin" })
    if (!res.ok) return null
    const blob = await res.blob()
    if (pins.length === 0) return blob.size <= MAX_BYTES ? new File([blob], `${name}.${extension[blob.type] ?? "png"}`, { type: blob.type || "image/png" }) : null
    const bitmap = await createImageBitmap(blob)
    const canvas = document.createElement("canvas")
    const { width } = bitmap
    canvas.width = width
    canvas.height = bitmap.height
    const g = canvas.getContext("2d")
    if (!g) return null
    g.drawImage(bitmap, 0, 0)
    bitmap.close()
    const r = Math.max(14, Math.round(Math.min(width, 2400) / 90))
    g.font = `700 ${Math.round(r * 1.1)}px system-ui, sans-serif`
    g.textAlign = "center"
    g.textBaseline = "middle"
    for (const p of pins) {
      g.beginPath()
      g.arc(p.x, p.y, r, 0, Math.PI * 2)
      g.fillStyle = PIN
      g.fill()
      g.lineWidth = Math.max(2, r / 6)
      g.strokeStyle = "#ffffff"
      g.stroke()
      g.fillStyle = "#ffffff"
      g.fillText(String(p.n), p.x, p.y + r * 0.05)
    }
    for (const [type, quality] of encodings) {
      const out = await toBlob(canvas, type, quality)
      if (out && out.type === type && out.size <= MAX_BYTES) return new File([out], `${name}.${extension[type]}`, { type })
    }
    return null
  } catch {
    return null
  }
}
