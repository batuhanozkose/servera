import {
  BaseEdge,
  EdgeLabelRenderer,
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
 * Where a line leaves and enters: the middle of the sides that face each other. Whichever
 * gap between the cards is wider, horizontal or vertical, decides the sides, so the line
 * re-routes itself as cards are dragged around.
 */
function anchors(s: Box, t: Box) {
  const sc = { x: s.x + s.w / 2, y: s.y + s.h / 2 }
  const tc = { x: t.x + t.w / 2, y: t.y + t.h / 2 }
  const hGap = Math.abs(tc.x - sc.x) - (s.w + t.w) / 2
  const vGap = Math.abs(tc.y - sc.y) - (s.h + t.h) / 2
  if (hGap >= vGap) {
    const right = tc.x >= sc.x
    return {
      sx: right ? s.x + s.w + GAP : s.x - GAP,
      sy: sc.y,
      sp: right ? Position.Right : Position.Left,
      tx: right ? t.x : t.x + t.w,
      ty: tc.y,
      tp: right ? Position.Left : Position.Right,
    }
  }
  const down = tc.y >= sc.y
  return {
    sx: sc.x,
    sy: down ? s.y + s.h + GAP : s.y - GAP,
    sp: down ? Position.Bottom : Position.Top,
    tx: tc.x,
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
  const [path, labelX, labelY] = getSmoothStepPath({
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
  const label = data.keys.length > 1 ? `${data.keys[0]} +${data.keys.length - 1}` : data.keys[0]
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
      {active && label && (
        <EdgeLabelRenderer>
          <div
            className="nodrag nopan pointer-events-none absolute rounded-full bg-surface px-2.5 py-1 font-mono text-[11px] font-medium text-fg shadow-[0_0_0_0.5px_var(--border-strong),0_6px_16px_-6px_rgb(0_0_0/0.35)] animate-scale-in"
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}
            title={data.keys.join(', ')}
          >
            {label}
          </div>
        </EdgeLabelRenderer>
      )}
    </g>
  )
})
