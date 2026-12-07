import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { toneBg, toneSoft, type StatusInfo, type Tone } from '@/lib/status'

export function Badge({ tone = 'neutral', children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  return (
    <span
      className={cn(
        'inline-flex h-5 items-center gap-1 rounded-md px-1.5 text-[11px] font-medium whitespace-nowrap',
        toneSoft[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

export function StatusDot({ info, className }: { info: StatusInfo; className?: string }) {
  return (
    <span className={cn('relative inline-flex size-2 shrink-0', className)} aria-hidden>
      {info.busy && <span className={cn('absolute inset-0 rounded-full animate-pulse-dot', toneBg[info.tone])} />}
      <span className={cn('relative inline-flex size-2 rounded-full', toneBg[info.tone])} />
    </span>
  )
}

export function StatusBadge({ info, className }: { info: StatusInfo; className?: string }) {
  return (
    <Badge tone={info.tone} className={className}>
      <StatusDot info={info} className="size-1.5 [&>span]:size-1.5" />
      {info.label}
    </Badge>
  )
}
