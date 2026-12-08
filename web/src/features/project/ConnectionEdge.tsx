import {
  BaseEdge,
  getSmoothStepPath,
  Position,
  useInternalNode,
  type Edge,
  type EdgeProps,
  type InternalNode,
} from '@xyflow/react'
import { memo } from 'react'
import { cn } from '@/lib/cn'

/**
 * How a connection looks: quiet when nothing is selected, lit when it touches the selected or
 * hovered service, faded when it does not.
 */
export type ConnectionState = 'idle' | 'active' | 'faded'
export type ConnectionEdgeData = { keys: string[]; state: ConnectionState }
export type ConnectionEdgeType = Edge<ConnectionEdgeData, 'connection'>

/** Space between a card and the start of a line; the arrow's tip touches the card it points at. */
const GAP = 4
/** Length and half-width of the arrowhead. */
const ARROW = 7
const ARROW_HALF = 4.5

type Box = { x: number; y: number; w: number; h: number }

function box(node: InternalNode): Box {
  const { x, y } = node.internals.positionAbsolute
  return { x, y, w: node.measured.width ?? 0, h: node.measured.height ?? 0 }
}

/**
 * Where a point on a side goes: as close to `toward` as the side allows, kept away from the
 * corners (a quarter of the side, at least 20 px), so lines leave cards cleanly.
 */
function slide(start: number, length: number, toward: number) {
  const margin = Math.min(Math.max(length * 0.25, 20), length / 2)
  return Math.min(Math.max(toward, start + margin), start + length - margin)
}

/**
 * Where a line leaves and enters (as on Railway): the sides that face each other, whichever gap
 * between the cards is wider deciding horizontal or vertical. Along those sides the ends slide
 * toward each other: cards side by side get a straight line across their common span, cards
 * offset get ends near the corner closest to the other card. Everything follows a drag.
 */
function anchors(s: Box, t: Box) {
  const sc = { x: s.x + s.w / 2, y: s.y + s.h / 2 }
  const tc = { x: t.x + t.w / 2, y: t.y + t.h / 2 }
  const hGap = Math.abs(tc.x - sc.x) - (s.w + t.w) / 2
  const vGap = Math.abs(tc.y - sc.y) - (s.h + t.h) / 2
  if (hGap >= vGap) {
    const right = tc.x >= sc.x
    // Shared vertical span: one straight line through its middle.
    const top = Math.max(s.y, t.y)
    const bottom = Math.min(s.y + s.h, t.y + t.h)
    const shared = bottom - top >= 24 ? (top + bottom) / 2 : null
    return {
      sx: right ? s.x + s.w + GAP : s.x - GAP,
      sy: shared ?? slide(s.y, s.h, tc.y),
      sp: right ? Position.Right : Position.Left,
      tx: right ? t.x : t.x + t.w,
      ty: shared ?? slide(t.y, t.h, sc.y),
      tp: right ? Position.Left : Position.Right,
    }
  }
  const down = tc.y >= sc.y
  const left = Math.max(s.x, t.x)
  const right = Math.min(s.x + s.w, t.x + t.w)
  const shared = right - left >= 24 ? (left + right) / 2 : null
  return {
    sx: shared ?? slide(s.x, s.w, tc.x),
    sy: down ? s.y + s.h + GAP : s.y - GAP,
    sp: down ? Position.Bottom : Position.Top,
    tx: shared ?? slide(t.x, t.w, sc.x),
    ty: down ? t.y : t.y + t.h,
    tp: down ? Position.Top : Position.Bottom,
  }
}

/** A filled triangle whose tip sits on (x, y), pointing into the side `side` of a card. */
function arrowhead(x: number, y: number, side: Position) {
  const [dx, dy] = { [Position.Top]: [0, 1], [Position.Bottom]: [0, -1], [Position.Left]: [1, 0], [Position.Right]: [-1, 0] }[side]
  const bx = x - dx * ARROW
  const by = y - dy * ARROW
  return `M ${x} ${y} L ${bx - dy * ARROW_HALF} ${by + dx * ARROW_HALF} L ${bx + dy * ARROW_HALF} ${by - dx * ARROW_HALF} Z`
}

/**
 * A service using another: a dashed, right-angled line from the user to the used, ending in an
 * arrowhead on the used service. It re-routes as cards move.
 */
export const ConnectionEdge = memo(function ConnectionEdge({ id, source, target, data }: EdgeProps<ConnectionEdgeType>) {
  const s = useInternalNode(source)
  const t = useInternalNode(target)
  if (!s || !t || !data) return null
  const a = anchors(box(s), box(t))
  // The line stops at the arrow's base; the arrow covers the rest up to the card.
  const [ex, ey] = { [Position.Top]: [0, -ARROW], [Position.Bottom]: [0, ARROW], [Position.Left]: [-ARROW, 0], [Position.Right]: [ARROW, 0] }[a.tp]
  const [path] = getSmoothStepPath({
    sourceX: a.sx,
    sourceY: a.sy,
    sourcePosition: a.sp,
    targetX: a.tx + ex,
    targetY: a.ty + ey,
    targetPosition: a.tp,
    borderRadius: 5,
    offset: 20,
  })
  const active = data.state === 'active'
  const faded = data.state === 'faded'
  const color = active ? 'var(--fg)' : 'var(--edge)'

  return (
    <g className={cn('connection transition-opacity duration-300', faded && 'opacity-[0.12]')}>
      <BaseEdge
        id={id}
        path={path}
        interactionWidth={24}
        className={cn('connection-line', active && 'is-active')}
        style={{ stroke: color, strokeWidth: active ? 1.5 : 1.25, transition: 'stroke 200ms ease-out' }}
      />
      <path d={arrowhead(a.tx, a.ty, a.tp)} style={{ fill: color, transition: 'fill 200ms ease-out' }} />
    </g>
  )
})
