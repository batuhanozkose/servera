import { Check } from 'lucide-react'
import { cn } from '@/lib/cn'

/** One option of a radio group shown as a card: a title, a line of explanation, an optional badge. */
export function Choice({
  on,
  onSelect,
  title,
  text,
  badge,
  disabled,
}: {
  on: boolean
  onSelect: () => void
  title: string
  text: string
  badge?: string
  disabled?: boolean
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        'flex flex-col items-start gap-1 rounded-[14px] px-4 py-3.5 text-left transition-colors disabled:opacity-50',
        on ? 'bg-accent-soft shadow-[inset_0_0_0_1.5px_var(--accent)]' : 'bg-surface-2/60 hover:bg-surface-2',
      )}
    >
      <span className="flex w-full items-center gap-2">
        <span className="text-[13.5px] font-semibold">{title}</span>
        {badge && <span className="text-[11.5px] font-medium text-fg-muted">{badge}</span>}
        {on && <Check className="ml-auto size-4" aria-hidden />}
      </span>
      <span className="text-[12.5px] leading-snug text-fg-muted">{text}</span>
    </button>
  )
}
