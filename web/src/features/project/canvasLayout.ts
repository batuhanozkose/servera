import type { CanvasService } from '@/lib/types'

export const NODE_WIDTH = 292
const GRID_X = NODE_WIDTH + 48
const GRID_Y = 210
/** Height a card occupies for collision checks (cards are about 150–190 px tall). */
const CARD_H = 190
const COLUMNS = 4


/**
 * Positions for services that were never placed: services stacked on the same spot (for
 * example all at 0,0 after an API-created project) are spread onto a grid client-side.
 * Nothing is persisted until the user drags a card.
 */
export function layoutPositions(items: CanvasService[]): Map<string, { x: number; y: number }> {
  const out = new Map<string, { x: number; y: number }>()
  const taken = new Set<string>()
  const key = (x: number, y: number) => `${Math.round(x)}:${Math.round(y)}`
  let slot = 0
  for (const it of items) {
    let { canvasX: x, canvasY: y } = it.service
    if (taken.has(key(x, y))) {
      do {
        x = (slot % COLUMNS) * GRID_X
        y = Math.floor(slot / COLUMNS) * GRID_Y
        slot++
      } while (taken.has(key(x, y)))
    }
    taken.add(key(x, y))
    out.set(it.service.id, { x, y })
  }
  return separate(out)
}

/**
 * Cards placed by hand when they were narrower can overlap now; nudge overlapping cards down,
 * on screen only (nothing is saved until the user drags).
 */
function separate(pos: Map<string, { x: number; y: number }>): Map<string, { x: number; y: number }> {
  const order = [...pos.entries()].sort((a, b) => a[1].y - b[1].y || a[1].x - b[1].x)
  const placed: Array<{ x: number; y: number }> = []
  const out = new Map<string, { x: number; y: number }>()
  const overlaps = (a: { x: number; y: number }, b: { x: number; y: number }) =>
    Math.abs(a.x - b.x) < NODE_WIDTH + 24 && Math.abs(a.y - b.y) < CARD_H + 24
  for (const [id, p] of order) {
    const q = { ...p }
    for (let guard = 0; guard < 50 && placed.some((o) => overlaps(o, q)); guard++) q.y += 24
    placed.push(q)
    out.set(id, q)
  }
  return out
}

/** A free spot to the right of the existing cards, for newly created services. */
export function nextFreePosition(items: CanvasService[]): { x: number; y: number } {
  if (!items.length) return { x: 0, y: 0 }
  const pos = [...layoutPositions(items).values()]
  const maxX = Math.max(...pos.map((p) => p.x))
  const minY = Math.min(...pos.map((p) => p.y))
  return { x: Math.round(maxX + GRID_X), y: Math.round(minY) }
}
