import { Search } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { cn } from '@/lib/cn'

const TAGS = [
  { key: 'service', hint: 'Filter by service' },
  { key: 'level', hint: 'Filter by severity' },
  { key: 'deployment', hint: 'Filter by deploy' },
  { key: 'replica', hint: 'Filter by replica' },
]
const LEVELS = ['error', 'warn', 'info', 'debug']

/**
 * The log search (docs/guides/logs.md): free text plus @tag:value filters. While typing a word
 * that starts with @, suggestions list the tags, the fields of structured lines, and once a tag
 * is chosen, its values. / focuses it from anywhere; Enter runs the search.
 */
export function SearchBox({
  value,
  onSubmit,
  services,
  attributes,
}: {
  value: string
  onSubmit: (q: string) => void
  services: string[]
  attributes: string[]
}) {
  const [text, setText] = useState(value)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (e.key === '/' && !(t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement || t.isContentEditable)) {
        e.preventDefault()
        input.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // The word being typed: the text after the last space.
  const word = text.slice(text.lastIndexOf(' ') + 1)
  const neg = word.startsWith('-')
  const bare = neg ? word.slice(1) : word
  const suggestions = useMemo(() => {
    type S = { label: string; insert: string; hint?: string; group: string }
    const out: S[] = []
    if (bare.startsWith('@') && bare.includes(':')) {
      const [tag, part] = [bare.slice(1, bare.indexOf(':')), bare.slice(bare.indexOf(':') + 1).toLowerCase()]
      const values = tag === 'service' ? services : tag === 'level' ? LEVELS : []
      for (const v of values) {
        if (v.toLowerCase().startsWith(part)) {
          const q = v.includes(' ') ? `"${v}"` : v
          out.push({ label: `@${tag}:${v}`, insert: `${neg ? '-' : ''}@${tag}:${q} `, group: 'Values' })
        }
      }
      return out
    }
    if (bare === '' || bare.startsWith('@')) {
      const part = bare.slice(1).toLowerCase()
      for (const t of TAGS) {
        if (t.key.startsWith(part)) out.push({ label: `@${t.key}`, insert: `${neg ? '-' : ''}@${t.key}:`, hint: t.hint, group: 'Tags' })
      }
      for (const a of attributes) {
        if (a.toLowerCase().startsWith(part)) out.push({ label: `@${a}`, insert: `${neg ? '-' : ''}@${a}:`, group: 'Attributes' })
      }
    }
    return out
  }, [bare, neg, services, attributes])

  const choose = (s: { insert: string }) => {
    const next = text.slice(0, text.length - word.length) + s.insert
    setText(next)
    setActive(0)
    input.current?.focus()
  }
  const show = open && suggestions.length > 0
  const groups = [...new Set(suggestions.map((s) => s.group))]

  return (
    <div className="relative min-w-0 flex-1">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          setOpen(false)
          onSubmit(text.trim())
        }}
        className="flex h-10 items-center gap-2.5 rounded-[12px] bg-[var(--field)] px-3.5 shadow-[inset_0_0_0_1px_var(--border)] focus-within:shadow-[inset_0_0_0_1.5px_var(--accent)]"
      >
        <Search className="size-4 shrink-0 text-fg-muted" />
        <input
          ref={input}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setOpen(true)
            setActive(0)
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setTimeout(() => setOpen(false), 120)}
          onKeyDown={(e) => {
            if (!show) return
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              setActive((a) => (a + 1) % suggestions.length)
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              setActive((a) => (a - 1 + suggestions.length) % suggestions.length)
            } else if (e.key === 'Tab' || (e.key === 'Enter' && bare.startsWith('@') && !bare.endsWith(' '))) {
              e.preventDefault()
              choose(suggestions[active])
            } else if (e.key === 'Escape') {
              setOpen(false)
            }
          }}
          placeholder="Filter and search logs"
          spellCheck={false}
          aria-label="Filter and search logs"
          className="h-full min-w-0 flex-1 bg-transparent font-mono text-[13px] outline-none placeholder:font-sans placeholder:text-fg-subtle"
        />
        <kbd className="rounded-[6px] bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-fg-muted">/</kbd>
      </form>

      {open && (
        <div className="absolute top-12 right-0 left-0 z-40 overflow-hidden rounded-[14px] bg-material shadow-pop backdrop-blur-xl animate-fade-in">
          {show && (
            <div className="max-h-80 overflow-y-auto p-1.5" role="listbox">
              {groups.map((g) => (
                <div key={g}>
                  <p className="px-3 pt-2 pb-1 text-[11px] font-semibold text-fg-subtle">{g}</p>
                  {suggestions.map((s, i) =>
                    s.group !== g ? null : (
                      <button
                        key={s.label}
                        type="button"
                        role="option"
                        aria-selected={i === active}
                        onMouseDown={(e) => {
                          e.preventDefault()
                          choose(s)
                        }}
                        onMouseEnter={() => setActive(i)}
                        className={cn(
                          'flex h-9 w-full items-center justify-between gap-3 rounded-[8px] px-3 text-left font-mono text-[13px]',
                          i === active && 'bg-surface-3',
                        )}
                      >
                        {s.label}
                        {s.hint && <span className="font-sans text-[12px] text-fg-muted">{s.hint}</span>}
                      </button>
                    ),
                  )}
                </div>
              ))}
            </div>
          )}
          <div className={cn('flex flex-wrap items-center gap-x-5 gap-y-2 px-4 py-3 text-[12px] text-fg-muted', show && 'border-t border-border')}>
            <span className="flex items-center gap-1.5">
              Tags:
              {TAGS.map((t) => (
                <code key={t.key} className="rounded-[6px] bg-surface-2 px-1.5 py-0.5 text-fg">
                  @{t.key}
                </code>
              ))}
            </span>
            <span className="flex items-center gap-1.5">
              Operators:
              {['-', 'AND', 'OR', '"…"', '*'].map((o) => (
                <code key={o} className="rounded-[6px] bg-surface-2 px-1.5 py-0.5 text-fg">
                  {o}
                </code>
              ))}
            </span>
            <span className="ml-auto text-fg-subtle">Enter to search</span>
          </div>
        </div>
      )}
    </div>
  )
}
