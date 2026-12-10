import { Check, Minus, Plus, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Switch } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import { useMatches } from './filter'

/**
 * A group of settings on the section rail: an icon on a vertical line, the title beside it, the
 * settings below. A section whose settings are all filtered out hides itself (`:has`).
 */
export function SettingsSection({
  id,
  title,
  icon,
  danger,
  last,
  children,
}: {
  id: string
  title: string
  icon: ReactNode
  danger?: boolean
  last?: boolean
  children: ReactNode
}) {
  return (
    <section
      id={`settings-${id}`}
      data-section={id}
      aria-labelledby={`settings-${id}-title`}
      className="relative scroll-mt-[calc(var(--settings-bar,72px)+12px)] pl-14 [&:not(:has([data-setting]))]:hidden"
    >
      {!last && <span aria-hidden className="absolute top-10 bottom-0 left-[19.5px] w-px bg-border" />}
      <span
        aria-hidden
        className={cn(
          'absolute top-0 left-0 flex size-10 items-center justify-center rounded-full bg-surface [&_svg]:size-[17px] [&_svg]:stroke-[1.75]',
          danger ? 'text-danger shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--danger)_45%,transparent)]' : 'text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)]',
        )}
      >
        {icon}
      </span>
      <h3 id={`settings-${id}-title`} className={cn('text-[19px] leading-10 font-semibold tracking-tight', danger && 'text-danger')}>
        {title}
      </h3>
      <div className="flex flex-col gap-9 pt-5 pb-14">{children}</div>
    </section>
  )
}

/** One setting: a title, at most one line saying what it does, then its control. */
export function Setting({
  title,
  description,
  keywords,
  action,
  children,
}: {
  title: string
  description?: ReactNode
  keywords?: string
  action?: ReactNode
  children?: ReactNode
}) {
  const visible = useMatches(title, typeof description === 'string' ? description : undefined, keywords)
  if (!visible) return null
  return (
    <div data-setting className="flex flex-col gap-3">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h4 className="text-[15px] font-semibold">{title}</h4>
          {description && <p className="mt-1 text-[13.5px] leading-relaxed text-fg-muted">{description}</p>}
        </div>
        {action}
      </div>
      {children}
    </div>
  )
}

/** An on/off setting as one row, switch on the right; what it enables opens below it. */
export function ToggleSetting({
  title,
  description,
  keywords,
  checked,
  onChange,
  disabled,
  children,
}: {
  title: string
  description?: string
  keywords?: string
  checked: boolean
  onChange: (v: boolean) => void
  disabled?: boolean
  children?: ReactNode
}) {
  const visible = useMatches(title, description, keywords)
  if (!visible) return null
  return (
    <div data-setting className="overflow-hidden rounded-[14px] bg-surface-2/60">
      <div className="flex items-center gap-4 px-4 py-3.5">
        <div className="min-w-0 flex-1">
          <h4 className="text-[15px] font-semibold">{title}</h4>
          {description && <p className="mt-1 text-[13.5px] leading-relaxed text-fg-muted">{description}</p>}
        </div>
        <Switch label={title} checked={checked} onChange={onChange} disabled={disabled} />
      </div>
      {checked && children && <div className="border-t border-border px-4 pt-3.5 pb-4">{children}</div>}
    </div>
  )
}

/**
 * A setting most services leave empty: only its "+ Add" button shows until it is used, and
 * Remove clears it again (progressive disclosure, instead of a wall of empty fields).
 */
export function OptionalSetting({
  title,
  description,
  keywords,
  addLabel,
  hasValue,
  onClear,
  children,
}: {
  title: string
  description?: ReactNode
  keywords?: string
  addLabel: string
  hasValue: boolean
  onClear: () => void
  children: ReactNode
}) {
  const [open, setOpen] = useState(hasValue)
  const shown = open || hasValue
  return (
    <Setting
      title={title}
      description={description}
      keywords={keywords}
      action={
        shown ? (
          <button
            type="button"
            onClick={() => {
              onClear()
              setOpen(false)
            }}
            className="shrink-0 text-[12.5px] font-medium text-fg-muted hover:text-fg"
          >
            Remove
          </button>
        ) : undefined
      }
    >
      {shown ? (
        children
      ) : (
        <div>
          <button
            type="button"
            onClick={() => setOpen(true)}
            className="inline-flex h-8 items-center gap-1.5 rounded-[10px] px-3 text-[13px] font-medium text-fg shadow-[inset_0_0_0_1px_var(--border-strong)] transition-colors hover:bg-surface-2"
          >
            <Plus className="size-3.5 text-fg-muted" />
            {addLabel}
          </button>
        </div>
      )}
    </Setting>
  )
}

/** Mutually exclusive options, each with a line saying what it means. */
export function ChoiceList<T extends string>({
  value,
  onChange,
  options,
  label,
  disabled,
}: {
  value: T
  onChange: (v: T) => void
  options: Array<{ value: T; label: string; description: string }>
  label: string
  disabled?: boolean
}) {
  return (
    <div role="radiogroup" aria-label={label} className="divide-y divide-border overflow-hidden rounded-[14px] bg-surface-2/60">
      {options.map((o) => {
        const on = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            role="radio"
            aria-checked={on}
            disabled={disabled}
            onClick={() => onChange(o.value)}
            className="flex w-full items-center gap-3.5 px-4 py-3 text-left transition-colors hover:bg-surface-3/40 disabled:pointer-events-none disabled:opacity-60"
          >
            <span
              aria-hidden
              className={cn(
                'flex size-[18px] shrink-0 items-center justify-center rounded-full transition-colors',
                on ? 'bg-accent' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
              )}
            >
              {on && <span className="size-[7px] rounded-full bg-accent-fg" />}
            </span>
            <span className="min-w-0 flex-1">
              <span className={cn('block text-[14px] font-medium', !on && 'text-fg-muted')}>{o.label}</span>
              <span className="mt-0.5 block text-[12.5px] leading-snug text-fg-muted">{o.description}</span>
            </span>
          </button>
        )
      })}
    </div>
  )
}

/** A short list of strings edited in place: each one removable, a field at the end to add. */
export function TagList({
  values,
  onChange,
  placeholder,
  label,
}: {
  values: string[]
  onChange: (v: string[]) => void
  placeholder: string
  label: string
}) {
  const [draft, setDraft] = useState('')
  const add = () => {
    const v = draft.trim()
    if (v && !values.includes(v)) onChange([...values, v])
    setDraft('')
  }
  return (
    <div className="overflow-hidden rounded-[12px] bg-[var(--field)] shadow-[inset_0_0_0_1px_var(--border-strong)]">
      {values.map((v) => (
        <div key={v} className="group flex h-10 items-center gap-2 border-b border-border pr-1.5 pl-3.5">
          <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{v}</span>
          <button
            type="button"
            aria-label={`Remove ${v}`}
            onClick={() => onChange(values.filter((x) => x !== v))}
            className="inline-flex size-7 items-center justify-center rounded-[7px] text-fg-subtle opacity-0 transition-opacity group-hover:opacity-100 hover:bg-surface-3 hover:text-fg focus-visible:opacity-100"
          >
            <X className="size-3.5" />
          </button>
        </div>
      ))}
      <div className="flex h-10 items-center gap-2 pr-1.5 pl-3.5">
        <input
          aria-label={label}
          spellCheck={false}
          placeholder={placeholder}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
          className="min-w-0 flex-1 bg-transparent font-mono text-[13px] outline-none placeholder:font-sans placeholder:text-fg-subtle"
        />
        {draft.trim() && (
          <button
            type="button"
            aria-label="Add"
            onClick={add}
            className="inline-flex size-7 items-center justify-center rounded-[7px] text-fg-muted hover:bg-surface-3 hover:text-fg"
          >
            <Check className="size-3.5" />
          </button>
        )}
      </div>
    </div>
  )
}

/** A whole number with − and + around it. */
export function Stepper({
  value,
  onChange,
  min,
  max,
  label,
  unit,
}: {
  value: number
  onChange: (v: number) => void
  min: number
  max: number
  label: string
  unit?: (n: number) => string
}) {
  return (
    <div className="inline-flex h-10 items-center rounded-[11px] bg-surface-2 p-1" role="group" aria-label={label}>
      <button
        type="button"
        aria-label="Fewer"
        disabled={value <= min}
        onClick={() => onChange(value - 1)}
        className="inline-flex size-8 items-center justify-center rounded-[8px] text-fg-muted hover:bg-surface-3 hover:text-fg disabled:opacity-40"
      >
        <Minus className="size-3.5" />
      </button>
      <span className="min-w-24 text-center text-[14px] font-medium tabular-nums" aria-live="polite">
        {value} {unit?.(value)}
      </span>
      <button
        type="button"
        aria-label="More"
        disabled={value >= max}
        onClick={() => onChange(value + 1)}
        className="inline-flex size-8 items-center justify-center rounded-[8px] text-fg-muted hover:bg-surface-3 hover:text-fg disabled:opacity-40"
      >
        <Plus className="size-3.5" />
      </button>
    </div>
  )
}

/** A value on a track, with its reading beside the label. */
export function Slider({
  label,
  value,
  onChange,
  min,
  max,
  step,
  format,
}: {
  label: string
  value: number
  onChange: (v: number) => void
  min: number
  max: number
  step: number
  format: (v: number) => string
}) {
  const pct = ((value - min) / (max - min)) * 100
  return (
    <label className="flex flex-col gap-2.5">
      <span className="flex items-baseline justify-between text-[13px]">
        <span className="text-fg-muted">
          {label} <span className="ml-1 font-semibold text-fg tabular-nums">{format(value)}</span>
        </span>
        <span className="text-[12px] text-fg-subtle tabular-nums">up to {format(max)}</span>
      </span>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        style={{ ['--pct' as string]: `${pct}%` }}
        className="settings-range h-5 w-full cursor-pointer appearance-none bg-transparent"
      />
    </label>
  )
}
