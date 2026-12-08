import { Info } from 'lucide-react'
import type { ReactNode } from 'react'
import { Tooltip } from './Tooltip'

/** An (i) beside a title: the explanation a page would otherwise print, on hover or focus. */
export function InfoTip({ children, label = 'More information' }: { children: ReactNode; label?: string }) {
  return (
    <Tooltip content={<span className="block max-w-72 leading-relaxed">{children}</span>} side="bottom">
      <button
        type="button"
        aria-label={label}
        className="inline-flex size-6 items-center justify-center rounded-full text-fg-subtle transition-colors hover:bg-surface-2 hover:text-fg"
      >
        <Info className="size-4" />
      </button>
    </Tooltip>
  )
}
