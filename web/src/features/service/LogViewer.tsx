import { ArrowDown, Search } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import { clockTime } from '@/lib/format'

export interface LogEntry {
  key: string
  ts: string
  stream: string
  text: string
  source?: string
}

const streamClass: Record<string, string> = {
  stderr: 'text-log-stderr',
  system: 'text-log-system',
}

/**
 * Monospace log view with a text filter and follow mode: it sticks to the bottom while new
 * lines arrive, unless the user scrolls up, in which case a "Jump to bottom" button appears.
 */
export function LogViewer({
  lines,
  toolbar,
  emptyText,
  status,
  className,
}: {
  lines: LogEntry[]
  toolbar?: ReactNode
  emptyText: ReactNode
  status?: ReactNode
  className?: string
}) {
  const [filter, setFilter] = useState('')
  const [follow, setFollow] = useState(true)
  const scroller = useRef<HTMLDivElement>(null)
  const needle = filter.trim().toLowerCase()
  const shown = useMemo(
    () => (needle ? lines.filter((l) => l.text.toLowerCase().includes(needle)) : lines),
    [lines, needle],
  )

  useLayoutEffect(() => {
    const el = scroller.current
    if (el && follow) el.scrollTop = el.scrollHeight
  }, [shown, follow])

  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const onScroll = () => {
      const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24
      setFollow(atBottom)
    }
    el.addEventListener('scroll', onScroll, { passive: true })
    return () => el.removeEventListener('scroll', onScroll)
  }, [])

  return (
    <div className={cn('flex min-h-0 flex-1 flex-col gap-2', className)}>
      <div className="flex items-center gap-2">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
          <Input
            aria-label="Filter log lines"
            placeholder="Filter logs"
            className="pl-8"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </div>
        {toolbar}
      </div>
      <div className="relative min-h-0 flex-1 overflow-hidden rounded-lg border border-border bg-log-bg">
        <div
          ref={scroller}
          role="log"
          aria-live="off"
          aria-label="Log output"
          tabIndex={0}
          className="h-full overflow-auto py-2 font-mono text-[12px] leading-[1.6]"
        >
          {shown.length === 0 ? (
            <div className="flex h-full items-center justify-center px-4 text-center font-sans text-[13px] text-fg-muted">
              {needle && lines.length ? `No lines match “${filter}”.` : emptyText}
            </div>
          ) : (
            shown.map((l) => (
              <div key={l.key} className="flex gap-3 px-3 hover:bg-surface-2/50 [content-visibility:auto]">
                <span className="shrink-0 text-fg-subtle tabular-nums select-none" title={l.ts}>
                  {clockTime(l.ts)}
                </span>
                {l.source && (
                  <span className="max-w-24 shrink-0 truncate text-fg-subtle select-none" title={l.source}>
                    {l.source}
                  </span>
                )}
                <span className={cn('min-w-0 flex-1 break-words whitespace-pre-wrap', streamClass[l.stream] ?? 'text-fg')}>
                  {needle ? highlight(l.text, needle) : l.text}
                </span>
              </div>
            ))
          )}
        </div>
        {!follow && shown.length > 0 && (
          <Button
            size="sm"
            variant="secondary"
            className="absolute right-3 bottom-3 shadow-pop"
            icon={<ArrowDown className="size-3.5" />}
            onClick={() => {
              setFollow(true)
              const el = scroller.current
              if (el) el.scrollTop = el.scrollHeight
            }}
          >
            Jump to bottom
          </Button>
        )}
      </div>
      {status && <div className="flex items-center justify-between text-xs text-fg-muted">{status}</div>}
    </div>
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
