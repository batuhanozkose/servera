import { useState } from 'react'
import type { LogHistogram } from '@/lib/types'
import { levelColor } from './logFormat'

const LEVELS = ['error', 'warn', 'info', 'debug'] as const

/**
 * How many lines each step of the range holds, stacked by level (errors on top, in red). Hover
 * shows the counts; a click narrows the range to that step.
 */
export function Histogram({ data, onPick }: { data: LogHistogram | undefined; onPick: (from: Date, until: Date) => void }) {
  const [hover, setHover] = useState<number | null>(null)
  const buckets = data?.buckets ?? []
  const max = Math.max(1, ...buckets.map((b) => b.error + b.warn + b.info + b.debug))
  const stepMs = buckets.length > 1 ? new Date(buckets[1].ts).getTime() - new Date(buckets[0].ts).getTime() : 60_000
  const time = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

  return (
    <div className="relative">
      <div className="flex h-12 items-end gap-[3px]" onMouseLeave={() => setHover(null)}>
        {buckets.length === 0
          ? Array.from({ length: 60 }, (_, i) => <span key={i} className="h-1 flex-1 rounded-[2px] bg-surface-2 animate-pulse" />)
          : buckets.map((b, i) => {
              const total = b.error + b.warn + b.info + b.debug
              return (
                <button
                  key={b.ts}
                  type="button"
                  aria-label={`${time(b.ts)}: ${total} lines`}
                  onMouseEnter={() => setHover(i)}
                  onClick={() => total > 0 && onPick(new Date(b.ts), new Date(new Date(b.ts).getTime() + stepMs))}
                  className="flex h-full flex-1 flex-col-reverse overflow-hidden rounded-[2px] transition-opacity hover:opacity-80"
                >
                  {total === 0 ? (
                    <span className="h-[3px] w-full rounded-[2px] bg-surface-2" />
                  ) : (
                    // Bottom to top: debug, info, warnings, errors.
                    [...LEVELS].reverse().map((l) =>
                      b[l] ? (
                        <span key={l} className="w-full" style={{ height: `${(b[l] / max) * 100}%`, background: levelColor[l], minHeight: 2 }} />
                      ) : null,
                    )
                  )}
                </button>
              )
            })}
      </div>
      <div className="mt-1.5 flex justify-between text-[11px] text-fg-subtle tabular-nums">
        <span>{buckets[0] ? time(buckets[0].ts) : '–'}</span>
        <span>{buckets.length ? time(buckets[buckets.length - 1].ts) : '–'}</span>
      </div>
      {hover != null && buckets[hover] && (
        <div
          className="pointer-events-none absolute top-14 z-20 min-w-44 -translate-x-1/2 rounded-[10px] bg-material px-3 py-2 text-[12px] shadow-pop backdrop-blur-xl"
          style={{ left: `${((hover + 0.5) / buckets.length) * 100}%` }}
        >
          <p className="mb-1 text-fg-muted tabular-nums">{new Date(buckets[hover].ts).toLocaleString()}</p>
          {LEVELS.map((l) =>
            buckets[hover][l] ? (
              <p key={l} className="flex items-center gap-2">
                <span className="size-2 rounded-full" style={{ background: levelColor[l] }} />
                <span className="flex-1 font-mono">@level:{l}</span>
                <span className="tabular-nums">{buckets[hover][l]}</span>
              </p>
            ) : null,
          )}
          {LEVELS.every((l) => !buckets[hover][l]) && <p className="text-fg-subtle">No lines</p>}
        </div>
      )}
    </div>
  )
}
