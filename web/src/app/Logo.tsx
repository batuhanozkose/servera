import { useEffect, useId, useState } from 'react'
import { cn } from '@/lib/cn'
import { MARK_CENTRE, MARK_HALVES, MARK_ROAD } from './mark'

// Whether the opening has played since the page loaded: the bar's mark opens once, not on every
// page change.
let openedOnce = false

/**
 * The Servera mark: a circle split by an S-shaped road (docs/brand.md). It takes the text colour.
 *
 * - `open` plays the opening: the circle starts whole and the road opens through it, from where
 *   you stand (lower left) to where it goes (upper right).
 * - `once` plays it the first time a mark appears after the page loads, and shows it open after.
 * - `loop` is the loader: the road opens, then closes again behind, as long as the wait lasts.
 *
 * Reduced Motion shows the mark open, still.
 */
export function Mark({ className, animated }: { className?: string; animated?: 'open' | 'once' | 'loop' }) {
  const id = useId()
  const [play] = useState(() => (animated === 'once' ? !openedOnce : Boolean(animated)))
  useEffect(() => {
    if (animated === 'once') openedOnce = true
  }, [animated])
  return (
    // Cropped to the circle with a little air, so it sits in a square the way an icon does.
    <svg viewBox="3 3 26 26" className={cn('fill-current', className)} aria-hidden>
      {MARK_HALVES.map((d) => (
        <path key={d} d={d} />
      ))}
      {play && (
        // The cover is the road's centre line drawn as a wide stroke, clipped to the road and the
        // circle; its dash slides off to open the road. A stroke, not a mask: Chrome does not repaint
        // animations inside a mask.
        <>
          <clipPath id={`${id}-circle`}>
            <circle cx="16" cy="16" r="12.4" />
          </clipPath>
          <clipPath id={`${id}-road`}>
            <path d={MARK_ROAD} />
          </clipPath>
          <g clipPath={`url(#${id}-circle)`}>
            <path
              d={MARK_CENTRE}
              pathLength={1}
              clipPath={`url(#${id}-road)`}
              className={animated === 'loop' ? 'mark-cover-loop' : 'mark-cover'}
              fill="none"
              stroke="currentColor"
              strokeWidth="6.8"
            />
          </g>
        </>
      )}
    </svg>
  )
}

export function Logo({ withText = true }: { withText?: boolean }) {
  return (
    <span className="flex items-center gap-2">
      <Mark className="size-6" animated="once" />
      {withText && <span className="text-[14px] font-semibold tracking-tight">Servera</span>}
    </span>
  )
}

/** A whole page or area that is waiting for its content: the mark, opening and closing its road. */
export function MarkLoader({ label = 'Loading', className }: { label?: string; className?: string }) {
  return (
    <div className={cn('flex h-full w-full items-center justify-center', className)} role="status" aria-label={label}>
      <Mark animated="loop" className="size-10 text-fg-subtle" />
    </div>
  )
}
