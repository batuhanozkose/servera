import { Check, Copy, Eye, EyeOff } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

function useCopy(value: string) {
  const [copied, setCopied] = useState(false)
  const copy = () =>
    void navigator.clipboard.writeText(value).then(() => {
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    })
  return { copied, copy }
}

/** The copy control that sits inside a field or block, as part of it rather than beside it. */
function CopyControl({ value, label }: { value: string; label: string }) {
  const { copied, copy } = useCopy(value)
  return (
    <button
      type="button"
      aria-label={copied ? 'Copied' : label}
      onClick={copy}
      className={cn(
        'inline-flex h-7 shrink-0 items-center gap-1.5 rounded-[7px] px-2.5 text-[12.5px] font-medium transition-colors',
        copied ? 'text-success' : 'text-fg-muted hover:bg-surface-3 hover:text-fg',
      )}
    >
      {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {copied ? 'Copied' : 'Copy'}
    </button>
  )
}

/** A read-only value with its copy button built in: IDs, tokens, secrets. */
export function CopyField({
  value,
  label = 'Copy',
  secret,
  id,
  className,
}: {
  value: string
  label?: string
  /** Masked until revealed, with an eye toggle in the field. */
  secret?: boolean
  id?: string
  className?: string
}) {
  const [shown, setShown] = useState(!secret)
  return (
    <div
      className={cn(
        'flex h-10 items-center gap-1 rounded-[10px] bg-[var(--field)] pr-1.5 pl-3.5 shadow-[inset_0_0_0_1px_var(--border-strong)]',
        className,
      )}
    >
      <input
        id={id}
        readOnly
        value={shown ? value : '•'.repeat(Math.min(value.length, 32))}
        onFocus={(e) => shown && e.currentTarget.select()}
        className="min-w-0 flex-1 bg-transparent font-mono text-[13px] text-fg outline-none"
      />
      {secret && (
        <button
          type="button"
          aria-label={shown ? 'Hide' : 'Show'}
          onClick={() => setShown((s) => !s)}
          className="inline-flex size-7 shrink-0 items-center justify-center rounded-[7px] text-fg-muted hover:bg-surface-3 hover:text-fg"
        >
          {shown ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
        </button>
      )}
      <span aria-hidden className="h-4 w-px bg-border" />
      <CopyControl value={value} label={label} />
    </div>
  )
}

/** A snippet with a title bar naming what it is, and a copy button for its whole text. */
export function CodeBlock({ title, code, tabs }: { title?: string; code: string; tabs?: ReactNode }) {
  return (
    <div className="overflow-hidden rounded-[12px] bg-log-bg shadow-[inset_0_0_0_1px_var(--border)]">
      <div className="flex h-10 items-center gap-2 border-b border-border pr-1.5 pl-3.5">
        {tabs ?? <span className="text-[12px] font-medium text-fg-muted">{title}</span>}
        <span className="flex-1" />
        <CopyControl value={code} label={`Copy ${title ?? 'snippet'}`} />
      </div>
      <pre className="overflow-x-auto px-4 py-3 font-mono text-[12.5px] leading-relaxed text-fg">{code}</pre>
    </div>
  )
}
