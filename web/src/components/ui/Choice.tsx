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
        'flex flex-col items-start gap-1 rounded-[14px] px-4 py-3.5 text-left transition-[background-color,box-shadow] disabled:opacity-50',
        // The unchosen option is a card of its own on any background: the surface colour and a
        // hairline, so the two read as a choice, not as one chosen card and a blank.
        on
          ? 'bg-accent-soft shadow-[inset_0_0_0_1.5px_var(--accent)]'
          : 'bg-surface shadow-[inset_0_0_0_1px_var(--border-strong)] hover:shadow-[inset_0_0_0_1px_var(--fg-subtle)]',
      )}
    >
      <span className="flex w-full items-center gap-2.5">
        {/* A radio's mark: hollow when not chosen, filled when it is. */}
        <span
          aria-hidden
          className={cn(
            'grid size-[18px] shrink-0 place-items-center rounded-full transition-colors',
            on ? 'bg-accent' : 'shadow-[inset_0_0_0_1.5px_var(--fg-subtle)]',
          )}
        >
          {on && <span className="size-[7px] rounded-full bg-accent-fg" />}
        </span>
        <span className="text-[13.5px] font-semibold">{title}</span>
        {badge && <span className="text-[11.5px] font-medium text-fg-muted">{badge}</span>}
      </span>
      <span className={cn('pl-[28px] text-[12.5px] leading-snug', on ? 'text-fg-muted' : 'text-fg-subtle')}>{text}</span>
    </button>
  )
}
