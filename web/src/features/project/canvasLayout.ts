import type { CanvasService } from '@/lib/types'

export const NODE_WIDTH = 264
const GRID_X = NODE_WIDTH + 48
const GRID_Y = 172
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
