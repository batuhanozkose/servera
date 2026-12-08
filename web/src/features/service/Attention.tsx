import { ChevronRight, TriangleAlert } from 'lucide-react'
import { cn } from '@/lib/cn'
import type { Attention } from '@/lib/types'
import { attentionPlace, useOpenAttention } from './openAttention'

/**
 * A service's "needs attention" items (experience.md, "Attention"): amber, never red; each says
 * what is wrong in a sentence and takes you to where it is fixed.
 */
export function AttentionList({
  projectId,
  serviceId,
  items,
  className,
}: {
  projectId: string
  serviceId: string
  items: Attention[]
  className?: string
}) {
  const open = useOpenAttention(projectId)
  return (
    <section className={className} aria-label="Needs attention">
      <h3 className="mb-3 px-1 text-[13px] font-semibold text-fg-muted">Needs Attention</h3>
      <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2">
        {items.map((a) => (
          <li key={a.kind + a.title}>
            <button
              type="button"
              onClick={() => open(serviceId, a)}
              className="group flex w-full items-start gap-3 px-4 py-3.5 text-left transition-colors hover:bg-surface-3"
            >
              <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
              <span className="min-w-0 flex-1">
                <span className="block text-[13.5px] font-medium break-words">{a.title}</span>
                {a.detail && <span className="mt-0.5 block text-[12.5px] leading-snug text-fg-muted">{a.detail}</span>}
              </span>
              <span className="mt-0.5 flex shrink-0 items-center gap-0.5 text-[12.5px] font-medium text-fg-muted group-hover:text-fg">
                {attentionPlace(a)}
                <ChevronRight className="size-3.5" aria-hidden />
              </span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The amber triangle and count a card or toolbar shows; nothing when there is nothing. */
export function AttentionMark({ count, className }: { count: number; className?: string }) {
  if (count === 0) return null
  return (
    <span className={cn('inline-flex items-center gap-1 text-[12.5px] font-semibold text-warning tabular-nums', className)}>
      <TriangleAlert className="size-[15px]" aria-hidden />
      {count}
    </span>
  )
}
