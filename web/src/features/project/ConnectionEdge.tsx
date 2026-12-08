import {
  BaseEdge,
  EdgeLabelRenderer,
  getBezierPath,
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

/** Space between a card and the end of a line. */
const GAP = 6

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
      tx: right ? t.x - GAP : t.x + t.w + GAP,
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
    ty: down ? t.y - GAP : t.y + t.h + GAP,
    tp: down ? Position.Top : Position.Bottom,
  }
}

/** A service using another: a curve from the user to the used, with a dot at each end. */
export const ConnectionEdge = memo(function ConnectionEdge({ id, source, target, data }: EdgeProps<ConnectionEdgeType>) {
  const s = useInternalNode(source)
  const t = useInternalNode(target)
  if (!s || !t || !data) return null
  const a = anchors(box(s), box(t))
  const [path, labelX, labelY] = getBezierPath({
    sourceX: a.sx,
    sourceY: a.sy,
    sourcePosition: a.sp,
    targetX: a.tx,
    targetY: a.ty,
    targetPosition: a.tp,
    curvature: 0.35,
  })
  const active = data.state === 'active'
  const faded = data.state === 'faded'
  const label = data.keys.length > 1 ? `${data.keys[0]} +${data.keys.length - 1}` : data.keys[0]

  return (
    <g className={cn('connection transition-opacity duration-300', faded && 'opacity-[0.12]')}>
      <BaseEdge
        id={id}
        path={path}
        interactionWidth={24}
        style={{
          stroke: active ? 'color-mix(in srgb, var(--fg) 38%, transparent)' : 'var(--edge)',
          strokeWidth: active ? 1.75 : 1.5,
          transition: 'stroke 200ms ease-out, stroke-width 200ms ease-out',
        }}
      />
      {active && <path d={path} className="connection-flow" fill="none" />}
      <circle cx={a.sx} cy={a.sy} r={3.5} className="connection-end" data-active={active || undefined} />
      <circle cx={a.tx} cy={a.ty} r={3.5} className="connection-end is-target" data-active={active || undefined} />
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
