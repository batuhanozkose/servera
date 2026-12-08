import { ArrowDown, ArrowUp, Download, Search } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { Kbd } from '@/components/ui/Kbd'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'

export interface LogEntry {
  key: string
  ts: string
  /** stdout, stderr, build or system: system lines (Servera's own) are set apart. */
  stream: string
  text: string
  source?: string
  /** What the line says about itself; errors and warnings get a coloured bar. */
  level?: 'error' | 'warn' | 'info'
}

const barClass = { error: 'bg-danger', warn: 'bg-warning', info: 'bg-border-strong' }

function stamp(iso: string): { day: string; time: string } {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return { day: '', time: '' }
  return {
    day: d.toLocaleDateString('en', { month: 'short', day: '2-digit' }),
    time: d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
  }
}

/**
 * A log as a two-column table (time, message) with a level bar on each line, a filter on `/`,
 * download, and follow mode: it sticks to the newest line unless the reader scrolls up.
 */
export function LogViewer({
  lines,
  toolbar,
  emptyText,
  status,
  className,
  filename = 'logs.txt',
}: {
  lines: LogEntry[]
  toolbar?: ReactNode
  emptyText: ReactNode
  status?: ReactNode
  className?: string
  filename?: string
}) {
  const [filter, setFilter] = useState('')
  const [follow, setFollow] = useState(true)
  const [atTop, setAtTop] = useState(true)
  const scroller = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const needle = filter.trim().toLowerCase()
  const shown = useMemo(() => (needle ? lines.filter((l) => l.text.toLowerCase().includes(needle)) : lines), [lines, needle])
  const multiDay = useMemo(() => lines.length > 1 && stamp(lines[0].ts).day !== stamp(lines[lines.length - 1].ts).day, [lines])
  const cols = multiDay ? '9.5rem 1fr' : '6.25rem 1fr'

  useLayoutEffect(() => {
    const el = scroller.current
    if (el && follow) el.scrollTop = el.scrollHeight
  }, [shown, follow])

  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const onScroll = () => {
      setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24)
      setAtTop(el.scrollTop < 24)
    }
    el.addEventListener('scroll', onScroll, { passive: true })
    return () => el.removeEventListener('scroll', onScroll)
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || isTypingTarget(e.target)) return
      if (!search.current?.offsetParent) return
      e.preventDefault()
      search.current.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const download = () => {
    const text = shown.map((l) => `${l.ts} ${l.text}`).join('\n')
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.click()
    URL.revokeObjectURL(url)
  }
  const jump = (to: 'top' | 'bottom') => {
    const el = scroller.current
    if (!el) return
    setFollow(to === 'bottom')
    el.scrollTo({ top: to === 'top' ? 0 : el.scrollHeight, behavior: 'smooth' })
  }

  return (
    <div className={cn('flex min-h-0 flex-1 flex-col gap-3', className)}>
      <div className="flex items-center gap-2">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
          <input
            ref={search}
            aria-label="Filter log lines"
            placeholder="Filter logs"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                setFilter('')
                e.currentTarget.blur()
              }
            }}
            className="h-9 w-full rounded-[10px] bg-[var(--field)] pr-10 pl-8.5 text-[13px] shadow-[inset_0_0_0_1px_var(--border-strong)] outline-none placeholder:text-fg-subtle focus:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)]"
          />
          {!filter && <Kbd className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2">/</Kbd>}
        </div>
        {toolbar}
        <IconButton label="Download" onClick={download} disabled={shown.length === 0}>
          <Download className="size-4" />
        </IconButton>
      </div>

      <div className="relative min-h-0 flex-1 overflow-hidden rounded-[14px] bg-log-bg shadow-[inset_0_0_0_1px_var(--border)]">
        <div ref={scroller} role="log" aria-live="off" aria-label="Log output" tabIndex={0} className="h-full overflow-auto">
          <div
            className="sticky top-0 z-[1] grid border-b border-border bg-log-bg/95 px-4 py-2 text-[11.5px] font-medium text-fg-subtle backdrop-blur"
            style={{ gridTemplateColumns: cols }}
          >
            <span className="pl-3">Time</span>
            <span>Message</span>
          </div>
          {shown.length === 0 ? (
            <div className="flex h-[calc(100%-33px)] items-center justify-center px-6 text-center text-[13px] text-fg-muted">
              {needle && lines.length ? `No lines match “${filter}”.` : emptyText}
            </div>
          ) : (
            <div className="py-1.5 font-mono text-[12px] leading-[1.65]">
              {shown.map((l) => {
                const t = stamp(l.ts)
                const level = l.level ?? (l.stream === 'stderr' ? 'error' : 'info')
                return (
                  <div
                    key={l.key}
                    style={{ gridTemplateColumns: cols }}
                    className={cn('grid px-4 [content-visibility:auto] hover:bg-surface-2/50', level === 'error' && 'bg-danger-soft/40')}
                  >
                    <span className="flex gap-2.5 text-fg-subtle tabular-nums select-none" title={l.ts}>
                      <span aria-hidden className={cn('my-[3px] w-[3px] shrink-0 rounded-full', barClass[level])} />
                      {multiDay && <span>{t.day}</span>}
                      {t.time}
                    </span>
                    <span
                      className={cn(
                        'min-w-0 break-words whitespace-pre-wrap',
                        l.stream === 'system' ? 'text-log-system' : level === 'error' ? 'text-log-stderr' : 'text-fg',
                      )}
                    >
                      {l.source && <span className="mr-2 text-fg-subtle select-none">{l.source}</span>}
                      {needle ? highlight(l.text, needle) : l.text}
                    </span>
                  </div>
                )
              })}
            </div>
          )}
        </div>
        {shown.length > 0 && (
          <div className="absolute right-3 bottom-3 flex flex-col gap-1.5">
            {!atTop && (
              <JumpButton label="Jump to the first line" onClick={() => jump('top')}>
                <ArrowUp className="size-3.5" />
              </JumpButton>
            )}
            {!follow && (
              <JumpButton label="Jump to the newest line" onClick={() => jump('bottom')}>
                <ArrowDown className="size-3.5" />
              </JumpButton>
            )}
          </div>
        )}
      </div>
      {status && <div className="flex items-center justify-between px-1 text-[12px] text-fg-muted">{status}</div>}
    </div>
  )
}

function JumpButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className="inline-flex size-8 items-center justify-center rounded-[9px] bg-surface-2 text-fg-muted shadow-[0_0_0_1px_var(--border-strong),0_6px_16px_-6px_rgb(0_0_0/0.4)] transition-colors hover:bg-surface-3 hover:text-fg"
    >
      {children}
    </button>
  )
}

function highlight(text: string, needle: string): ReactNode {
  const lower = text.toLowerCase()
  const out: ReactNode[] = []
  let i = 0
  let n = 0
  while (i < text.length) {
    const j = lower.indexOf(needle, i)
    if (j < 0) {
      out.push(text.slice(i))
      break
    }
    if (j > i) out.push(text.slice(i, j))
    out.push(
      <mark key={n++} className="rounded-sm bg-warning/30 text-inherit">
        {text.slice(j, j + needle.length)}
      </mark>,
    )
    i = j + needle.length
  }
  return out
}
