import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { cn } from '@/lib/cn'
import { seriesColor } from './catalog'


export interface ChartSeries {
  id: string
  name: string
  slot: number
  values: Array<number | null>
}

const M = { top: 8, right: 16, bottom: 26 }

/** A round maximum for the y axis and its four steps; counts step by whole numbers. */
function niceScale(max: number, integer: boolean): { top: number; ticks: number[] } {
  if (!(max > 0)) return integer ? { top: 4, ticks: [0, 1, 2, 3, 4] } : { top: 1, ticks: [0, 0.25, 0.5, 0.75, 1] }
  const raw = Math.max(max / 4, integer ? 1 : 0)
  const mag = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag
  const top = step * 4
  return { top, ticks: [0, step, step * 2, step * 3, top] }
}

function timeLabel(d: Date, spanMs: number) {
  if (spanMs > 36 * 3600_000) return d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' }) + ' ' + d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}

/**
 * A line per item over time (dataviz skill): step lines, one y axis, a recessive grid, a legend
 * under the plot, and a crosshair whose tooltip lists every item's value at that step. Gaps
 * (no value) break the line rather than invent one.
 */
export function TimeChart({
  times,
  series,
  format,
  height = 220,
  integer = false,
  className,
}: {
  times: string[]
  series: ChartSeries[]
  format: (v: number) => string
  height?: number
  /** Counts: the axis steps by whole numbers. */
  integer?: boolean
  className?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(600)
  const [hover, setHover] = useState<number | null>(null)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setWidth(Math.max(240, e.contentRect.width)))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const dates = useMemo(() => times.map((t) => new Date(t)), [times])
  const max = Math.max(0, ...series.flatMap((s) => s.values.filter((v): v is number => v != null)))
  const hasValues = series.some((s) => s.values.some((v) => v != null))
  // Without data only the baseline is drawn, under the "No data" note.
  const scale = niceScale(max, integer)
  const top = scale.top
  const ticks = hasValues ? scale.ticks : [0]
  // The y labels' column fits the longest label.
  const left = 14 + Math.max(...ticks.map((t) => format(t).length)) * 6.6
  const ML = { ...M, left }
  const plotW = width - ML.left - ML.right
  const plotH = height - M.top - M.bottom
  const n = dates.length
  const x = (i: number) => ML.left + (n <= 1 ? 0 : (i / (n - 1)) * plotW)
  const y = (v: number) => M.top + plotH - (v / top) * plotH
  const span = n > 1 ? dates[n - 1].getTime() - dates[0].getTime() : 0
  const xTicks = useMemo(() => {
    const want = Math.max(2, Math.floor(plotW / 90))
    const every = Math.max(1, Math.ceil((n - 1) / want))
    return Array.from({ length: n }, (_, i) => i).filter((i) => i % every === 0)
  }, [n, plotW])

  // Step lines: hold each value until the next step; a gap ends the line.
  const paths = series.map((s) => {
    let d = ''
    let open = false
    s.values.forEach((v, i) => {
      if (v == null) {
        open = false
        return
      }
      const px = x(i)
      const py = y(v)
      if (!open) {
        d += `M${px},${py}`
        open = true
      } else {
        d += `V${py}`
      }
      const next = i + 1 < n ? x(i + 1) : px
      d += `H${next}`
    })
    return d
  })
  const hasData = hasValues
  // A value with no neighbour would draw a line of no length: it gets a dot instead.
  const lonely = series.flatMap((s) =>
    s.values.flatMap((v, i) =>
      v != null && s.values[i - 1] == null && (i === n - 1 || s.values[i + 1] == null)
        ? [{ key: `${s.id}:${i}`, cx: x(i), cy: y(v), slot: s.slot }]
        : [],
    ),
  )

  const onMove = (e: React.MouseEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    const px = e.clientX - r.left
    if (px < ML.left || px > width - M.right || n === 0) return setHover(null)
    setHover(Math.min(n - 1, Math.max(0, Math.round(((px - ML.left) / plotW) * (n - 1)))))
  }

  const tip = hover != null && hasData
  const tipLeft = hover != null ? x(hover) : 0
  const tipOnLeft = tipLeft > width / 2

  return (
    <div className={cn('flex flex-col gap-3', className)}>
      <div ref={box} className="relative" style={{ height }}>
        <svg width={width} height={height} onMouseMove={onMove} onMouseLeave={() => setHover(null)} role="img" aria-label="Chart">
          {ticks.map((t) => (
            <g key={t}>
              <line x1={ML.left} x2={width - M.right} y1={y(t)} y2={y(t)} stroke="var(--border)" strokeWidth={1} />
              <text x={ML.left - 10} y={y(t)} dy="0.32em" textAnchor="end" className="fill-fg-subtle text-[11px] tabular-nums">
                {format(t)}
              </text>
            </g>
          ))}
          {xTicks.map((i) => (
            <text
              key={i}
              x={x(i)}
              y={height - 6}
              // Labels at the ends stay inside the plot instead of running off it.
              textAnchor={x(i) > width - 44 ? 'end' : x(i) < ML.left + 30 ? 'start' : 'middle'}
              className="fill-fg-subtle text-[11px] tabular-nums"
            >
              {timeLabel(dates[i], span)}
            </text>
          ))}
          {paths.map((d, i) => (
            <path key={series[i].id} d={d} fill="none" stroke={seriesColor(series[i].slot)} strokeWidth={2} strokeLinejoin="round" />
          ))}
          {lonely.map((d) => (
            <circle key={d.key} cx={d.cx} cy={d.cy} r={3} fill={seriesColor(d.slot)} />
          ))}
          {tip && (
            <g>
              <line x1={tipLeft} x2={tipLeft} y1={M.top} y2={M.top + plotH} stroke="var(--border-strong)" strokeWidth={1} />
              {series.map((s) => {
                const v = s.values[hover]
                return v == null ? null : (
                  <circle key={s.id} cx={tipLeft} cy={y(v)} r={4} fill={seriesColor(s.slot)} stroke="var(--surface)" strokeWidth={2} />
                )
              })}
            </g>
          )}
        </svg>
        {!hasData && (
          <p className="pointer-events-none absolute inset-0 flex items-center justify-center pl-12 text-[13px] text-fg-subtle">
            No data in this range
          </p>
        )}
        {tip && (
          <div
            className="pointer-events-none absolute top-2 z-10 min-w-48 rounded-[10px] bg-material px-3 py-2.5 text-[12px] shadow-pop backdrop-blur-xl"
            style={tipOnLeft ? { right: width - tipLeft + 12 } : { left: tipLeft + 12 }}
          >
            <p className="mb-1.5 text-fg-muted tabular-nums">{dates[hover].toLocaleString()}</p>
            <ul className="flex flex-col gap-1">
              {series.map((s) => (
                <li key={s.id} className="flex items-center gap-2">
                  <span className="size-2 shrink-0 rounded-full" style={{ background: seriesColor(s.slot) }} />
                  <span className="min-w-0 flex-1 truncate">{s.name}</span>
                  <span className="pl-3 font-medium tabular-nums">{s.values[hover] == null ? '–' : format(s.values[hover]!)}</span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
      {series.length > 1 && (
        <ul className="flex flex-wrap gap-x-4 gap-y-1 pl-1 text-[12px] text-fg-muted" aria-label="Legend">
          {series.map((s) => (
            <li key={s.id} className="flex items-center gap-1.5">
              <span className="size-2 rounded-full" style={{ background: seriesColor(s.slot) }} />
              {s.name}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
