import { useEffect, useRef } from "react"
import { MARK_PATH, MARK_VIEWBOX } from "../lib/mark"

type Particle = { tx: number; ty: number; x: number; y: number; a: number; w: number; h: number; phase: number; speed: number; order: number; alpha: number }

const clamp = (v: number, lo = 0, hi = 1) => Math.min(hi, Math.max(lo, v))
const ease = (v: number) => v * v * (3 - 2 * v)

function drawPara(ctx: CanvasRenderingContext2D, w: number, h: number) {
  const dx = h * 0.5
  ctx.beginPath()
  ctx.moveTo(-w / 2 + dx / 2, -h / 2)
  ctx.lineTo(w / 2 + dx / 2, -h / 2)
  ctx.lineTo(w / 2 - dx / 2, h / 2)
  ctx.lineTo(-w / 2 - dx / 2, h / 2)
  ctx.closePath()
}

export default function ClosingField() {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    const host = wrap.current
    const cv = canvas.current
    if (!host || !cv) return
    const ctx = cv.getContext("2d")
    if (!ctx) return

    const mq = window.matchMedia("(prefers-reduced-motion: reduce)")
    const style = getComputedStyle(document.documentElement)
    const orchid = style.getPropertyValue("--primary").trim() || "#ff96ff"
    const plum = style.getPropertyValue("--plum-rule").trim() || "#543554"

    let width = 0
    let height = 0
    let dpr = 1
    let particles: Particle[] = []
    let raf = 0
    let visible = false
    let hover = 0
    let hoverGoal = 0
    let scroll = 0
    const pointer = { x: -999, y: -999 }


    const build = () => {
      const rect = host.getBoundingClientRect()
      width = Math.max(1, rect.width)
      height = Math.max(1, rect.height)
      dpr = Math.min(window.devicePixelRatio || 1, 2)
      cv.width = Math.round(width * dpr)
      cv.height = Math.round(height * dpr)

      const markW = Math.min(width * 0.78, 560)
      const markH = markW * (MARK_VIEWBOX.h / MARK_VIEWBOX.w)
      const ox = (width - markW) / 2
      const oy = (height - markH) / 2
      const scale = markW / MARK_VIEWBOX.w

      const off = document.createElement("canvas")
      off.width = Math.round(width)
      off.height = Math.round(height)
      const octx = off.getContext("2d", { willReadFrequently: true })!
      octx.translate(ox, oy)
      octx.scale(scale, scale)
      octx.fill(new Path2D(MARK_PATH))
      const data = octx.getImageData(0, 0, off.width, off.height).data

      const cw = markW / 20
      const ch = cw * 0.56
      const slant = ch * 0.5
      const covered = (x: number, y: number) => {
        const px = Math.round(x)
        const py = Math.round(y)
        return px >= 0 && py >= 0 && px < off.width && py < off.height && data[(py * off.width + px) * 4 + 3] > 128
      }
      const lattice: [number, number][] = []
      for (let row = 0, y = oy - ch; y < oy + markH + ch; row++, y += ch) {
        const shift = -((row * slant) % cw)
        for (let x = ox - cw + shift; x < ox + markW + cw; x += cw) {
          const cx = x + cw / 2
          const cy = y + ch / 2
          const corners = [covered(cx - cw * 0.3, cy - ch * 0.3), covered(cx + cw * 0.3, cy - ch * 0.3), covered(cx - cw * 0.3, cy + ch * 0.3), covered(cx + cw * 0.3, cy + ch * 0.3)]
          if (covered(cx, cy) && corners.filter(Boolean).length >= 3) lattice.push([cx, cy])
        }
      }
      for (let i = lattice.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1))
        ;[lattice[i], lattice[j]] = [lattice[j], lattice[i]]
      }
      particles = lattice.map(([tx, ty], i) => ({
        tx,
        ty,
        x: Math.random() * width,
        y: Math.random() * height,
        a: (Math.random() - 0.5) * 2.2,
        w: cw - 3,
        h: ch - 3,
        phase: Math.random() * Math.PI * 2,
        speed: 0.25 + Math.random() * 0.5,
        order: (i / lattice.length) * 0.35,
        alpha: 0.45 + Math.random() * 0.55,
      }))
    }

    const render = (time: number, p: number) => {
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.clearRect(0, 0, width, height)
      for (const q of particles) {
        const local = ease(clamp((p - q.order) / 0.65))
        const wobble = (1 - local) * 26
        const hx = q.x + Math.sin(time * 0.0006 * q.speed + q.phase) * wobble
        const hy = q.y + Math.cos(time * 0.0005 * q.speed + q.phase * 1.3) * wobble
        let x = hx + (q.tx - hx) * local
        let y = hy + (q.ty - hy) * local
        const dx = x - pointer.x
        const dy = y - pointer.y
        const d = Math.hypot(dx, dy)
        if (d < 70 && local > 0.5) {
          const push = (1 - d / 70) * 14
          x += (dx / (d || 1)) * push
          y += (dy / (d || 1)) * push
        }
        const rot = q.a * (1 - local)
        ctx.save()
        ctx.translate(x, y)
        ctx.rotate(rot)
        drawPara(ctx, q.w * (0.75 + 0.25 * local), q.h * (0.75 + 0.25 * local))
        ctx.globalAlpha = q.alpha + (1 - q.alpha) * local
        ctx.fillStyle = orchid
        ctx.fill()
        ctx.globalAlpha = 1
        ctx.lineWidth = 1
        ctx.strokeStyle = plum
        ctx.stroke()
        ctx.restore()
      }
    }

    const scrollProgress = () => {
      const r = host.getBoundingClientRect()
      const vh = window.innerHeight
      return clamp((vh * 0.92 - r.top) / (vh * 0.4 + r.height * 0.3))
    }

    const frame = (time: number) => {
      scroll = scrollProgress()
      hover += (hoverGoal - hover) * 0.08
      render(time, Math.max(scroll, hover))
      if (visible) raf = requestAnimationFrame(frame)
    }

    const start = () => {
      if (mq.matches) {
        render(0, 1)
        return
      }
      if (!raf && visible) raf = requestAnimationFrame(frame)
    }
    const stop = () => {
      cancelAnimationFrame(raf)
      raf = 0
    }

    build()
    render(0, mq.matches ? 1 : scrollProgress())

    const io = new IntersectionObserver(
      ([e]) => {
        visible = e.isIntersecting
        if (visible) start()
        else stop()
      },
      { rootMargin: "80px" },
    )
    io.observe(host)

    const ro = new ResizeObserver(() => {
      build()
      render(0, mq.matches ? 1 : Math.max(scrollProgress(), hover))
    })
    ro.observe(host)

    const move = (e: PointerEvent) => {
      const r = host.getBoundingClientRect()
      pointer.x = e.clientX - r.left
      pointer.y = e.clientY - r.top
      hoverGoal = 1
    }
    const leave = () => {
      pointer.x = pointer.y = -999
      hoverGoal = 0
    }
    host.addEventListener("pointermove", move)
    host.addEventListener("pointerleave", leave)
    const onMq = () => {
      stop()
      if (mq.matches) render(0, 1)
      else start()
    }
    mq.addEventListener("change", onMq)

    return () => {
      stop()
      io.disconnect()
      ro.disconnect()
      host.removeEventListener("pointermove", move)
      host.removeEventListener("pointerleave", leave)
      mq.removeEventListener("change", onMq)
    }
  }, [])

  return (
    <div ref={wrap} className="relative h-[17rem] w-full sm:h-[22rem]" role="img" aria-label="Small parallelograms drift, then line up into the turbo-12f mark">
      <canvas ref={canvas} className="absolute inset-0 size-full" style={{ width: "100%", height: "100%" }} />
    </div>
  )
}
