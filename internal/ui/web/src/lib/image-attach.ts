export const IMAGE_MAX_BYTES = 5 * 1024 * 1024
export const IMAGE_MAX_PER_TURN = 5
export const IMAGE_ACCEPT = "image/png,image/jpeg,image/webp,image/gif,.png,.jpg,.jpeg,.webp,.gif"

const ALLOWED_MIME = new Set(["image/png", "image/jpeg", "image/webp", "image/gif"])
const ALLOWED_EXT = /\.(png|jpe?g|webp|gif)$/i

export type DraftImage = {
  id: string
  file: File
  name: string
  previewUrl: string
  size: number
}

export function formatImageBytes(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  if (bytes >= 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`
  return `${bytes} B`
}

function isAllowedImageFile(file: File): boolean {
  if (file.type === "image/svg+xml" || /\.svg$/i.test(file.name)) return false
  if (file.type) return ALLOWED_MIME.has(file.type.toLowerCase())
  return ALLOWED_EXT.test(file.name)
}

export function validateImageBatch(existingCount: number, files: readonly File[]): { accepted: File[]; errors: string[] } {
  const accepted: File[] = []
  const errors: string[] = []
  let slots = Math.max(0, IMAGE_MAX_PER_TURN - existingCount)

  for (const file of files) {
    if (!isAllowedImageFile(file)) {
      errors.push(`${file.name}: unsupported file type (allowed: PNG, JPEG, WebP, GIF).`)
      continue
    }
    if (file.size === 0) {
      errors.push(`${file.name}: image file is empty.`)
      continue
    }
    if (file.size > IMAGE_MAX_BYTES) {
      errors.push(`${file.name}: exceeds 5 MiB limit.`)
      continue
    }
    if (slots <= 0) {
      errors.push(`At most ${IMAGE_MAX_PER_TURN} images per turn; ${file.name} was not added.`)
      continue
    }
    accepted.push(file)
    slots--
  }
  return { accepted, errors }
}

let seq = 0

export function toDraftImages(files: readonly File[]): DraftImage[] {
  return files.map((file) => {
    seq += 1
    const previewUrl = typeof URL.createObjectURL === "function" ? URL.createObjectURL(file) : ""
    return {
      id: `draft-img-${seq}-${file.name}`,
      file,
      name: file.name || `image-${seq}.png`,
      previewUrl,
      size: file.size,
    }
  })
}

export function revokeDraftImages(images: readonly DraftImage[]) {
  if (typeof URL.revokeObjectURL !== "function") return
  for (const img of images) {
    if (img.previewUrl) URL.revokeObjectURL(img.previewUrl)
  }
}

export function pastedImages(dt: DataTransfer | null): File[] {
  if (!dt) return []
  const out: File[] = []
  if (dt.items && dt.items.length > 0) {
    for (const item of Array.from(dt.items)) {
      if (item.kind !== "file") continue
      const f = item.getAsFile()
      if (f && (f.type.startsWith("image/") || ALLOWED_EXT.test(f.name))) out.push(f)
    }
    if (out.length > 0) return out
  }
  return Array.from(dt.files ?? []).filter((f) => f.type.startsWith("image/") || ALLOWED_EXT.test(f.name))
}

export function droppedImages(dt: DataTransfer | null): File[] {
  if (!dt?.files?.length) return []
  return Array.from(dt.files)
}

export function buildTurnFormData(
  fields: Record<string, string | string[]>,
  images: readonly Pick<DraftImage, "file">[],
): Record<string, string | string[]> | FormData {
  if (images.length === 0) return fields
  const fd = new FormData()
  for (const [k, v] of Object.entries(fields)) {
    if (Array.isArray(v)) {
      for (const item of v) {
        fd.append(k, item)
      }
    } else {
      fd.set(k, v)
    }
  }
  for (const img of images) {
    fd.append("images", img.file, img.file.name || "image.png")
  }
  return fd
}
