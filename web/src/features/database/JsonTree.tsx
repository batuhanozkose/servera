import { ChevronRight } from 'lucide-react'
import { createContext, useContext, useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { isObject, wrapperParts } from './shell'

const BARE_KEY = /^[A-Za-z_$][\w$]*$/

/**
 * A MongoDB value as a tree: objects and arrays open and close, values are coloured by kind
 * (strings, numbers, true/false/null, typed values such as ObjectId("…")), in the shell's notation.
 * The first levels open; deeper or long ones start closed and say what they hold.
 */
// How a tree opens: by depth and size, or every level open or closed (Expand All, Collapse All).
type Expand = 'auto' | 'all' | 'none'
const ExpandContext = createContext<Expand>('auto')

/** Change `expand` together with the tree's key: nodes read it when they first render. */
export function JsonTree({ value, className, expand = 'auto' }: { value: unknown; className?: string; expand?: Expand }) {
  return (
    <ExpandContext.Provider value={expand}>
      <div className={cn('font-mono text-[12.5px] leading-[1.65]', className)}>
        {isObject(value) && !wrapperParts(value) ? (
          <Entries value={value} depth={0} />
        ) : Array.isArray(value) ? (
          <Entries value={value} depth={0} />
        ) : (
          <Leaf value={value} />
        )}
      </div>
    </ExpandContext.Provider>
  )
}

function Entries({ value, depth }: { value: Record<string, unknown> | unknown[]; depth: number }) {
  const entries: Array<[string, unknown]> = Array.isArray(value) ? value.map((v, i) => [String(i), v]) : Object.entries(value)
  if (entries.length === 0) return <span className="text-fg-subtle">{Array.isArray(value) ? '[]' : '{}'}</span>
  return (
    <ul>
      {entries.map(([k, v]) => (
        <Node key={k} name={k} index={Array.isArray(value)} value={v} depth={depth} />
      ))}
    </ul>
  )
}

function KeyLabel({ name, index }: { name: string; index: boolean }) {
  if (index) return <span className="text-fg-subtle">{name}</span>
  return <span className="text-fg">{BARE_KEY.test(name) ? name : JSON.stringify(name)}</span>
}

/** A short list of plain values reads best on one line: [ "admin", "billing" ]. */
function shortList(value: unknown): value is unknown[] {
  return (
    Array.isArray(value) &&
    value.length > 0 &&
    value.every((x) => x === null || typeof x !== 'object' || (isObject(x) && !!wrapperParts(x))) &&
    JSON.stringify(value).length <= 64
  )
}

function Node({ name, index, value, depth }: { name: string; index: boolean; value: unknown; depth: number }) {
  const nested = ((isObject(value) && !wrapperParts(value)) || Array.isArray(value)) && !shortList(value)
  const size = nested ? (Array.isArray(value) ? value.length : Object.keys(value as object).length) : 0
  // Open the first two levels unless they are long; deeper ones open on demand.
  const expand = useContext(ExpandContext)
  const [open, setOpen] = useState(expand === 'all' || (expand === 'auto' && depth < 2 && size <= 25))
  if (!nested) {
    return (
      <li className="flex min-w-0 gap-1.5 pl-[18px]">
        <span className="shrink-0">
          <KeyLabel name={name} index={index} />
          <span className="text-fg-subtle">:</span>
        </span>
        <span className="min-w-0 break-words">
          <Leaf value={value} />
        </span>
      </li>
    )
  }
  const isArray = Array.isArray(value)
  const summary = isArray ? `${size} ${size === 1 ? 'item' : 'items'}` : `${size} ${size === 1 ? 'field' : 'fields'}`
  return (
    <li>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        aria-label={`${open ? 'Close' : 'Open'} ${name}`}
        className="group/key flex items-center gap-0.5 rounded-[4px] text-left hover:bg-surface-3/60"
      >
        <ChevronRight className={cn('size-4 shrink-0 text-fg-subtle transition-transform', open && 'rotate-90')} aria-hidden />
        <KeyLabel name={name} index={index} />
        <span className="text-fg-subtle">:</span>
        <span className="ml-1.5 text-fg-subtle">{isArray ? '[' : '{'}</span>
        {!open && (
          <span className="ml-1 text-fg-subtle">
            … {isArray ? ']' : '}'} <span className="font-sans text-[11.5px]">{summary}</span>
          </span>
        )}
      </button>
      {open && (
        <>
          <div className="ml-[7px] border-l border-border pl-[9px]">
            <Entries value={value as Record<string, unknown> | unknown[]} depth={depth + 1} />
          </div>
          <span className="pl-[18px] text-fg-subtle">{isArray ? ']' : '}'}</span>
        </>
      )}
    </li>
  )
}

/** A value that does not open: coloured by kind. */
function Leaf({ value }: { value: unknown }): ReactNode {
  if (value === null || value === undefined) return <span className="text-[var(--syntax-literal)]">null</span>
  if (typeof value === 'boolean') return <span className="text-[var(--syntax-literal)]">{String(value)}</span>
  if (typeof value === 'number') return <span className="text-[var(--syntax-number)]">{String(value)}</span>
  if (typeof value === 'string') return value.length > LONG_TEXT ? <LongText value={value} /> : <span className="text-[var(--syntax-string)]">{JSON.stringify(value)}</span>
  if (isObject(value)) {
    const w = wrapperParts(value)
    if (w) {
      return (
        <span>
          <span className="text-[var(--syntax-type)]">{w.name}</span>
          <span className="text-fg-subtle">(</span>
          <span className={w.argKind === 'string' ? 'text-[var(--syntax-string)]' : 'text-[var(--syntax-number)]'}>{w.arg}</span>
          <span className="text-fg-subtle">)</span>
        </span>
      )
    }
    if (Object.keys(value).length === 0) return <span className="text-fg-subtle">{'{}'}</span>
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return <span className="text-fg-subtle">[]</span>
    return (
      <span>
        <span className="text-fg-subtle">[ </span>
        {value.map((x, i) => (
          <span key={i}>
            {i > 0 && <span className="text-fg-subtle">, </span>}
            <Leaf value={x} />
          </span>
        ))}
        <span className="text-fg-subtle"> ]</span>
      </span>
    )
  }
  return <span>{JSON.stringify(value)}</span>
}

const LONG_TEXT = 280

/** A long text shows its start, and all of it on request: one value should not fill the screen. */
function LongText({ value }: { value: string }) {
  const [all, setAll] = useState(false)
  return (
    <span>
      <span className="text-[var(--syntax-string)]">{all ? JSON.stringify(value) : `${JSON.stringify(value.slice(0, LONG_TEXT)).slice(0, -1)}…`}</span>{' '}
      <button type="button" onClick={() => setAll(!all)} className="font-sans text-[11.5px] text-fg-muted underline-offset-2 hover:text-fg hover:underline">
        {all ? 'Show less' : `Show all ${value.length.toLocaleString('en-US')} characters`}
      </button>
    </span>
  )
}
