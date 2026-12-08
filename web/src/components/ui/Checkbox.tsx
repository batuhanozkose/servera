import { Check, Minus } from 'lucide-react'
import { cn } from '@/lib/cn'

/** The visual box only; the row around it is the control (role="checkbox"). */
export function CheckboxMark({ checked, mixed }: { checked: boolean; mixed?: boolean }) {
  const on = checked || mixed
  return (
    <span
      aria-hidden
      className={cn(
        'flex size-[18px] shrink-0 items-center justify-center rounded-[5px] transition-colors',
        on ? 'bg-accent text-accent-fg' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
      )}
    >
      {mixed && !checked ? <Minus className="size-3" strokeWidth={3} /> : checked && <Check className="size-3" strokeWidth={3} />}
    </span>
  )
}
