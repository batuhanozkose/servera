import { useEffect, useRef } from 'react'
import { MARK_HALVES } from '@/app/mark'

/** An ordered (Bayer) dither threshold, 0..1, for a 4×4 cell: the retro grain of the field. */
const BAYER = [0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5].map((v) => (v + 0.5) / 16)

const GAP = 9 // px between dots
const DOT = 2 // px, a dot's side

/**
 * The new-project page's backdrop: the Servera mark as a field of dots, rising like a planet from
 * the bottom of the screen, dithered so it fades into the dot grid of the canvas. A slow band of
 * light crosses it; it stands still for reduced motion and while the tab is hidden.
 */
export function MarkField({ className }: { className?: string }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const canvas = ref.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    let dots: Array<{ x: number; y: number; level: number }> = []
    let base: HTMLCanvasElement | null = null
    let ink = '255,255,255'
    let frame = 0
    let width = 0
    let height = 0

    const build = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      width = canvas.clientWidth
      height = canvas.clientHeight
      canvas.width = Math.round(width * dpr)
      canvas.height = Math.round(height * dpr)
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      const fg = getComputedStyle(document.documentElement).getPropertyValue('--fg').trim() || '#ffffff'
      ink = toRGB(fg)

      // The mark, large and low: its circle's top third shows above the bottom edge.
      const mask = document.createElement('canvas')
      mask.width = width
      mask.height = height
      const m = mask.getContext('2d')!
      const size = Math.max(width * 0.95, height * 1.35)
      m.translate(width / 2 - size / 2, height * 0.58)
      m.scale(size / 26, size / 26)
      m.translate(-3, -3)
      m.fillStyle = '#fff'
      for (const d of MARK_HALVES) m.fill(new Path2D(d))
      const pixels = m.getImageData(0, 0, width, height).data

      dots = []
      base = document.createElement('canvas')
      base.width = canvas.width
      base.height = canvas.height
      const b = base.getContext('2d')!
      b.setTransform(dpr, 0, 0, dpr, 0, 0)
      for (let gy = 0, y = GAP / 2; y < height; y += GAP, gy++) {
        for (let gx = 0, x = GAP / 2; x < width; x += GAP, gx++) {
          const inside = pixels[(Math.floor(y) * width + Math.floor(x)) * 4] / 255
          // Brighter towards the bottom, where the mark rises; dithered into dots or none.
          const glow = Math.pow(y / height, 2.2)
          const level = inside * (0.55 + 0.45 * glow) + (1 - inside) * glow * 0.18
          const t = BAYER[(gy % 4) * 4 + (gx % 4)]
          const on = level > t * 0.9
          b.fillStyle = `rgba(${ink},${on ? 0.07 + level * 0.3 : 0.055})`
          b.fillRect(x - DOT / 2, y - DOT / 2, DOT, DOT)
          if (on && inside > 0.5) dots.push({ x, y, level })
        }
      }
    }

    const draw = (time: number) => {
      ctx.clearRect(0, 0, width, height)
      if (base) ctx.drawImage(base, 0, 0, width, height)
      if (still) return
      // A soft diagonal band of light that crosses the mark every 11 seconds.
      const phase = ((time / 11000) % 1) * 1.6 - 0.3
      for (const d of dots) {
        const along = (d.x / width) * 0.7 + (d.y / height) * 0.3
        const lit = Math.max(0, 1 - Math.abs(along - phase) / 0.12)
        if (lit > 0.02) {
          ctx.fillStyle = `rgba(${ink},${lit * 0.32 * d.level})`
          ctx.fillRect(d.x - DOT / 2, d.y - DOT / 2, DOT, DOT)
        }
      }
    }

    let last = 0
    const loop = (time: number) => {
      frame = requestAnimationFrame(loop)
      if (document.hidden || time - last < 33) return // about 30 frames a second
      last = time
      draw(time)
    }

    build()
    draw(0)
    if (!still) frame = requestAnimationFrame(loop)
    const resize = new ResizeObserver(() => {
      build()
      draw(performance.now())
    })
    resize.observe(canvas)
    // A theme change repaints in the new ink.
    const theme = new MutationObserver(() => {
      build()
      draw(performance.now())
    })
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'class'] })
    return () => {
      cancelAnimationFrame(frame)
      resize.disconnect()
      theme.disconnect()
    }
  }, [])
  return <canvas ref={ref} aria-hidden className={className} />
}

/** "r,g,b" of a CSS colour (#rgb, #rrggbb or rgb()). */
function toRGB(css: string): string {
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(css)
  if (hex) {
    const h = hex[1].length === 3 ? [...hex[1]].map((c) => c + c).join('') : hex[1]
    return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)).join(',')
  }
  const rgb = /rgba?\(([^)]+)\)/.exec(css)
  if (rgb) return rgb[1].split(',').slice(0, 3).map((v) => v.trim()).join(',')
  return '255,255,255'
}
