/** A small area chart for metric history; points are plotted left to right. */
export function Sparkline({
  label,
  value,
  points,
  max,
  format,
}: {
  label: string
  value: string
  points: number[]
  max?: number
  format: (v: number) => string
}) {
  const W = 280
  const H = 48
  const peak = Math.max(max ?? 0, Math.max(...points, 0) * 1.2, 0.0001)
  const step = points.length > 1 ? W / (points.length - 1) : W
  const xy = points.map((p, i) => [i * step, H - (p / peak) * (H - 4) - 2] as const)
  const line = xy.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
  const area = xy.length ? `${line} L${xy[xy.length - 1][0].toFixed(1)},${H} L0,${H} Z` : ''
  const hi = points.length ? Math.max(...points) : 0
  return (
    <figure>
      <figcaption className="mb-1 flex items-baseline justify-between text-xs">
        <span className="text-fg-muted">{label}</span>
        <span className="font-medium tabular-nums">{value}</span>
      </figcaption>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="h-12 w-full overflow-visible rounded-md bg-bg-subtle"
        role="img"
        aria-label={`${label}: ${points.length} samples, peak ${format(hi)}`}
      >
        {points.length > 1 ? (
          <>
            <path d={area} className="fill-accent/15" />
            <path d={line} className="fill-none stroke-accent" strokeWidth={1.5} vectorEffect="non-scaling-stroke" />
          </>
        ) : (
          <text x={W / 2} y={H / 2 + 4} textAnchor="middle" className="fill-fg-subtle text-[10px]">
            no data yet
          </text>
        )}
      </svg>
      <p className="mt-1 text-[11px] text-fg-subtle">peak {format(hi)}</p>
    </figure>
  )
}
