import { Image as ImageIcon, X } from "@phosphor-icons/react"
import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type DragEvent } from "react"

import type { ImageAttachment } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { toast } from "@/components/optics/sonner"
import {
  type DraftImage,
  droppedImages,
  formatImageBytes,
  IMAGE_ACCEPT,
  IMAGE_MAX_PER_TURN,
  pastedImages,
  revokeDraftImages,
  toDraftImages,
  validateImageBatch,
} from "@/lib/image-attach"
import { cn } from "@/lib/utils"

export type PreviewImage = {
  name: string
  url: string
  detail?: string
}

export function useDraftImages(blocked: boolean) {
  const [images, setImages] = useState<DraftImage[]>([])
  const [dragging, setDragging] = useState(false)
  const imagesRef = useRef<DraftImage[]>([])

  useEffect(() => () => revokeDraftImages(imagesRef.current), [])

  const addFiles = useCallback(
    (raw: readonly File[]) => {
      if (blocked || raw.length === 0) return
      const { accepted, errors } = validateImageBatch(imagesRef.current.length, raw)
      for (const err of errors) toast.error(err)
      if (accepted.length === 0) return
      const added = toDraftImages(accepted)
      const room = Math.max(0, IMAGE_MAX_PER_TURN - imagesRef.current.length)
      if (added.length > room) revokeDraftImages(added.slice(room))
      const kept = added.slice(0, room)
      const next = [...imagesRef.current, ...kept]
      imagesRef.current = next
      setImages(next)
    },
    [blocked],
  )

  const removeImage = useCallback((id: string) => {
    const removed = imagesRef.current.filter((item) => item.id === id)
    revokeDraftImages(removed)
    const next = imagesRef.current.filter((item) => item.id !== id)
    imagesRef.current = next
    setImages(next)
  }, [])

  const clearImages = useCallback(() => {
    revokeDraftImages(imagesRef.current)
    imagesRef.current = []
    setImages([])
  }, [])

  const onDragOver = useCallback(
    (e: DragEvent) => {
      if (blocked) return
      if (Array.from(e.dataTransfer?.types ?? []).includes("Files")) {
        e.preventDefault()
        setDragging(true)
      }
    },
    [blocked],
  )

  const onDragLeave = useCallback((e: DragEvent) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
  }, [])

  const onDrop = useCallback(
    (e: DragEvent) => {
      e.preventDefault()
      setDragging(false)
      if (blocked) return
      addFiles(droppedImages(e.dataTransfer))
    },
    [addFiles, blocked],
  )

  const onPaste = useCallback(
    (e: ClipboardEvent) => {
      const files = pastedImages(e.clipboardData)
      if (files.length === 0) return
      e.preventDefault()
      if (blocked) return
      addFiles(files)
    },
    [addFiles, blocked],
  )

  return {
    images,
    dragging,
    addFiles,
    removeImage,
    clearImages,
    dropProps: { onDragOver, onDragLeave, onDrop },
    onPaste,
  }
}

export function AttachImagesButton({
  disabled,
  count,
  onFiles,
}: {
  disabled?: boolean
  count: number
  onFiles: (files: File[]) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const atCap = count >= IMAGE_MAX_PER_TURN
  return (
    <>
      <input
        ref={input}
        type="file"
        multiple
        accept={IMAGE_ACCEPT}
        aria-label="Choose image files"
        className="sr-only"
        tabIndex={-1}
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          e.target.value = ""
          if (files.length > 0) onFiles(files)
        }}
      />
      <Button
        type="button"
        variant="ghost"
        size="lg"
        disabled={disabled || atCap}
        aria-label="Attach images"
        onClick={() => input.current?.click()}
      >
        <ImageIcon aria-hidden /> Attach images
      </Button>
    </>
  )
}

export function DraftImageStrip({
  images,
  disabled,
  onRemove,
  onPreview,
}: {
  images: readonly DraftImage[]
  disabled?: boolean
  onRemove: (id: string) => void
  onPreview: (img: PreviewImage) => void
}) {
  if (images.length === 0) return null
  return (
    <ul className="flex flex-wrap gap-2" aria-label="Attached images">
      {images.map((img) => (
        <li key={img.id} className="bg-muted/50 relative flex items-center gap-2 rounded-lg border p-1.5 pr-2">
          <button
            type="button"
            onClick={() => onPreview({ name: img.name, url: img.previewUrl, detail: formatImageBytes(img.size) })}
            aria-label={`Preview ${img.name}`}
            className="focus-visible:ring-ring shrink-0 overflow-hidden rounded border bg-background focus-visible:ring-2 focus-visible:outline-none"
          >
            <img src={img.previewUrl} alt={img.name} className="h-12 w-12 object-cover" />
          </button>
          <div className="min-w-0 text-left">
            <p className="max-w-28 truncate text-xs font-medium">{img.name}</p>
            <p className="text-muted-foreground text-[11px]">{formatImageBytes(img.size)}</p>
          </div>
          <button
            type="button"
            disabled={disabled}
            onClick={() => onRemove(img.id)}
            aria-label={`Remove ${img.name}`}
            className="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-6 shrink-0 items-center justify-center rounded-full hover:bg-muted focus-visible:ring-2 focus-visible:outline-none disabled:opacity-50"
          >
            <X className="size-3.5" aria-hidden />
          </button>
        </li>
      ))}
    </ul>
  )
}

export function MessageImages({
  images,
  hasText,
  onPreview,
}: {
  images: readonly ImageAttachment[]
  hasText: boolean
  onPreview: (img: PreviewImage) => void
}) {
  if (images.length === 0) return null
  return (
    <div className={cn("flex max-w-full flex-wrap gap-2 overflow-hidden", hasText && "mt-2")}>
      {images.map((im) => (
        <button
          key={im.url}
          type="button"
          onClick={() => onPreview({ name: im.name, url: im.url, detail: `${im.mimeType} · ${formatImageBytes(im.bytes)}` })}
          aria-label={`View ${im.name} full size`}
          className="focus-visible:ring-ring block max-w-full overflow-hidden rounded-lg border bg-background/60 focus-visible:ring-2 focus-visible:outline-none"
        >
          <img src={im.url} alt={im.name} className="block h-auto max-h-48 w-auto max-w-full object-contain" />
        </button>
      ))}
    </div>
  )
}

export function ImagePreviewDialog({ image, onClose }: { image: PreviewImage | null; onClose: () => void }) {
  return (
    <Dialog open={image !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogPopup className="sm:max-w-4xl" containerClassName="gap-3 pb-5 sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="pr-8 truncate">{image?.name}</DialogTitle>
          <DialogDescription>{image?.detail || "Attached image preview"}</DialogDescription>
        </DialogHeader>
        {image && (
          <div className="flex max-h-[75vh] w-full items-center justify-center overflow-auto rounded-md bg-muted/40 p-2">
            <img src={image.url} alt={image.name} className="h-auto max-h-[70vh] w-auto max-w-full object-contain rounded" />
          </div>
        )}
      </DialogPopup>
    </Dialog>
  )
}
