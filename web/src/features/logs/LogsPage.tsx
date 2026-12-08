import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ArrowDown, ArrowLeft, ArrowUp, Download, Pause, Play, ScrollText } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { projectLogsRoute } from '@/app/router'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useCanvas, useProject } from '@/lib/queries'
import type { Environment, LogRecord } from '@/lib/types'
import { Histogram } from './Histogram'
import { LogDetail } from './LogDetail'
import { download, exportLogs, isRelative, levelColor, stamp, zoneLabel } from './logFormat'
import { RangePicker } from './RangePicker'
import { SearchBox } from './SearchBox'

/**
 * Logs (experience.md, "Logs"; ADR 0020): every service of the environment in one stream,
 * searchable over any range the store keeps, with a histogram of volume by level, a line's full
 * detail beside the list, the lines around it, live tail, and export.
 */
export function LogsPage() {
  const { projectId } = projectLogsRoute.useParams()
  const search = projectLogsRoute.useSearch()
  const navigate = useNavigate({ from: projectLogsRoute.fullPath })
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env =
    environments.find((e) => e.id === search.env) ?? environments.find((e) => e.slug === 'production') ?? environments[0]
  const canvas = useCanvas(projectId, env?.id)
  const from = search.from ?? '15m'
  const until = isRelative(from) ? undefined : search.until
  const q = search.q ?? ''
  const relative = isRelative(from)
  const [live, setLive] = useState(true)
  const [exporter, setExporter] = useState<{ lines: LogRecord[] }>({ lines: [] })
  const setSearch = useCallback(
    (patch: Partial<typeof search>) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true }),
    [navigate],
  )

  const attributes = useQuery({
    queryKey: ['log-attributes', projectId, env?.id],
    queryFn: () => api.logAttributes(projectId, env!.id),
    enabled: !!env,
    staleTime: 60_000,
  })
  const histogram = useQuery({
    queryKey: ['log-histogram', projectId, env?.id, q, from, until],
    queryFn: () => api.logHistogram(projectId, env!.id, { q, from, until }),
    enabled: !!env,
    refetchInterval: relative && live ? 10_000 : false,
  })
  const services = useMemo(() => (canvas.data?.services ?? []).map((s) => s.service.name), [canvas.data])
  // Stable, so the stream's effect runs when its lines change, not on every render here.
  const onLines = useCallback((lines: LogRecord[]) => setExporter({ lines }), [])
  const onLeaveContext = useCallback(() => setSearch({ log: undefined }), [setSearch])

  if (!env) return null
  const name = `${project.data?.project.slug ?? 'logs'}-${env.slug}-${new Date().toISOString().slice(0, 19)}`
  const doExport = (format: 'text' | 'json' | 'csv', how: 'download' | 'copy') => {
    const lines = exporter.lines
    const text = exportLogs(lines, format)
    if (how === 'copy') {
      void navigator.clipboard.writeText(text).then(() => toast.success(`${lines.length} lines copied`))
    } else {
      download(`${name}.${format === 'text' ? 'log' : format === 'json' ? 'jsonl' : 'csv'}`, text, format === 'csv' ? 'text/csv' : 'text/plain')
    }
  }

  return (
    <div className="flex h-full flex-col">
      <div className="flex flex-col gap-4 border-b border-border px-5 pt-5 pb-4">
        <div className="flex items-center gap-2.5">
          <SearchBox
            key={q}
            value={q}
            onSubmit={(v) => setSearch({ q: v || undefined, log: undefined })}
            services={services}
            attributes={attributes.data?.attributes ?? []}
          />
          <MenuRoot>
            <Tooltip content="Download or copy" side="bottom">
              <MenuTrigger
                aria-label="Download or copy logs"
                className="inline-flex size-10 shrink-0 items-center justify-center rounded-[12px] text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2 hover:text-fg"
              >
                <Download className="size-4" />
              </MenuTrigger>
            </Tooltip>
            <MenuContent align="end" className="min-w-52">
              <MenuLabel>Download {exporter.lines.length} lines as…</MenuLabel>
              <MenuItem onSelect={() => doExport('text', 'download')}>Plain Text</MenuItem>
              <MenuItem onSelect={() => doExport('json', 'download')}>JSON</MenuItem>
              <MenuItem onSelect={() => doExport('csv', 'download')}>CSV</MenuItem>
              <MenuSeparator />
              <MenuLabel>Copy as…</MenuLabel>
              <MenuItem onSelect={() => doExport('text', 'copy')}>Plain Text</MenuItem>
              <MenuItem onSelect={() => doExport('json', 'copy')}>JSON</MenuItem>
              <MenuItem onSelect={() => doExport('csv', 'copy')}>CSV</MenuItem>
            </MenuContent>
          </MenuRoot>
          <RangePicker from={from} until={until} onChange={(f, u) => setSearch({ from: f, until: u, log: undefined })} />
          <Tooltip content={!relative ? 'Live tail follows a quick range' : live ? 'Pause live tail' : 'Follow new lines'} side="bottom">
            <button
              type="button"
              aria-pressed={relative && live}
              aria-label={live ? 'Pause live tail' : 'Resume live tail'}
              disabled={!relative}
              onClick={() => setLive((l) => !l)}
              className={cn(
                'inline-flex size-10 shrink-0 items-center justify-center rounded-[12px] transition-colors disabled:opacity-40',
                relative && live
                  ? 'bg-success-soft text-success'
                  : 'text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2',
              )}
            >
              {relative && live ? <Pause className="size-4" /> : <Play className="size-4" />}
            </button>
          </Tooltip>
        </div>
        <Histogram
          data={histogram.data}
          onPick={(a, b) => setSearch({ from: a.toISOString(), until: b.toISOString(), log: undefined })}
        />
      </div>

      <LogStream
        key={`${env.id}|${q}|${from}|${until ?? ''}`}
        projectId={projectId}
        env={env}
        q={q}
        from={from}
        until={until}
        live={relative && live}
        permalink={search.log}
        onLines={onLines}
        onLeaveContext={onLeaveContext}
      />
    </div>
  )
}

/** The lines of one search: the newest page of its range, older pages on demand, newer ones while live. */
function LogStream({
  projectId,
  env,
  q,
  from,
  until,
  live,
  permalink,
  onLines,
  onLeaveContext,
}: {
  projectId: string
  env: Environment
  q: string
  from: string
  until?: string
  live: boolean
  permalink?: number
  onLines: (lines: LogRecord[]) => void
  onLeaveContext: () => void
}) {
  const first = useQuery({
    queryKey: ['logs', projectId, env.id, q, from, until],
    queryFn: () => api.logs(projectId, env.id, { q, from, until, limit: 300 }),
    staleTime: Infinity,
    gcTime: 0,
  })
  const [older, setOlder] = useState<LogRecord[]>([])
  const [newer, setNewer] = useState<LogRecord[]>([])
  const [olderCursor, setOlderCursor] = useState<{ cursor?: string; more: boolean } | null>(null)
  const [newestCursor, setNewestCursor] = useState<string | undefined>(undefined)
  const [context, setContext] = useState<{ focus: number; lines: LogRecord[] } | null>(null)
  const [selected, setSelected] = useState<number | null>(permalink ?? null)
  const [expanded, setExpanded] = useState(false)
  const list = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const keepScroll = useRef<number | null>(null)

  const page = first.data
  const hasMore = olderCursor ? olderCursor.more : (page?.hasMore ?? false)
  const lines = useMemo(() => [...older, ...(page?.entries ?? []), ...newer], [older, page, newer])
  const shown = context?.lines ?? lines
  useEffect(() => onLines(shown), [shown, onLines])

  const openContext = useCallback(
    async (id: number) => {
      try {
        const res = await api.logContext(projectId, env.id, id)
        setContext({ focus: res.focus, lines: res.entries })
        setSelected(id)
        requestAnimationFrame(() => document.getElementById(`log-${id}`)?.scrollIntoView({ block: 'center' }))
      } catch (e) {
        toast.error(errorMessage(e))
      }
    },
    [env.id, projectId],
  )
  // A permalink opens its line among the lines around it.
  const opened = useRef(false)
  useEffect(() => {
    if (permalink && !opened.current) {
      opened.current = true
      void openContext(permalink)
    }
  }, [permalink, openContext])

  // Live tail: newer lines every two seconds.
  const after = newestCursor ?? page?.newest
  useEffect(() => {
    if (!live || context || !page) return
    const t = setInterval(async () => {
      try {
        const next = await api.logs(projectId, env.id, { q, from, after, limit: 500 })
        if (next.entries.length) {
          setNewer((ls) => [...ls, ...next.entries].slice(-5000))
          setNewestCursor(next.newest)
        }
      } catch {
        /* the next tick tries again */
      }
    }, 2000)
    return () => clearInterval(t)
  }, [live, context, page, projectId, env.id, q, from, after])

  const loadOlder = async () => {
    const cursor = olderCursor?.cursor ?? page?.oldest
    if (!cursor) return
    const res = await api.logs(projectId, env.id, { q, from, until, before: cursor, limit: 300 })
    keepScroll.current = list.current ? list.current.scrollHeight - list.current.scrollTop : null
    setOlder((ls) => [...res.entries, ...ls])
    setOlderCursor({ cursor: res.oldest ?? cursor, more: res.hasMore })
  }

  useLayoutEffect(() => {
    const el = list.current
    if (!el) return
    if (keepScroll.current != null) {
      el.scrollTop = el.scrollHeight - keepScroll.current
      keepScroll.current = null
    } else if (stick.current && !context) {
      el.scrollTop = el.scrollHeight
    }
  }, [shown, context])

  const toTop = () => list.current?.scrollTo({ top: 0, behavior: 'smooth' })
  const toBottom = () => {
    const el = list.current
    if (el) el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
  }

  const index = shown.findIndex((l) => l.id === selected)
  const current = index >= 0 ? shown[index] : null
  const link = current ? `${window.location.origin}/projects/${projectId}/logs?env=${env.id}&log=${current.id}` : ''

  return (
    <>
      {context && (
        <div className="flex items-center gap-3 border-b border-border bg-surface-2/50 px-5 py-2 text-[13px]">
          <button
            type="button"
            onClick={() => {
              setContext(null)
              onLeaveContext()
            }}
            className="inline-flex items-center gap-1.5 font-medium hover:underline"
          >
            <ArrowLeft className="size-4" /> Back to the search
          </button>
          <span className="text-fg-muted">The lines just before and after the selected one, from the same service.</span>
        </div>
      )}
      <div className="flex min-h-0 flex-1">
        {(!expanded || !current) && (
          <div className={cn('relative flex min-w-0 flex-col', current ? 'w-[42%]' : 'flex-1')}>
            <div className="grid grid-cols-[176px_140px_1fr] gap-4 border-b border-border px-5 py-2.5 text-[12px] font-medium text-fg-muted">
              <span>Time ({zoneLabel()})</span>
              <span>Service</span>
              <span>Data</span>
            </div>
            <div
              ref={list}
              onScroll={(e) => {
                const el = e.currentTarget
                stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
              }}
              className="min-h-0 flex-1 overflow-y-auto font-mono text-[12.5px]"
            >
              {first.isPending ? (
                <Placeholder title="Your logs are loading…" text="Reading the range from the log store." />
              ) : first.isError ? (
                <Placeholder title="Could not read the logs" text={errorMessage(first.error)} />
              ) : shown.length === 0 ? (
                <Placeholder
                  title="No lines in this range"
                  text={q ? 'Nothing matches the search. Try a wider range or fewer filters.' : 'The services wrote nothing here. Try a wider range.'}
                />
              ) : (
                <>
                  {!context &&
                    (hasMore ? (
                      <div className="flex justify-center py-3">
                        <button
                          type="button"
                          onClick={() => void loadOlder()}
                          className="inline-flex h-8 items-center gap-1.5 rounded-[9px] px-3 font-sans text-[12.5px] font-medium shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2"
                        >
                          <ArrowUp className="size-3.5" /> Load older lines
                        </button>
                      </div>
                    ) : (
                      <RangeEdge>You reached the start of the range</RangeEdge>
                    ))}
                  {shown.map((l) => (
                    <LogRow
                      key={l.id}
                      log={l}
                      compact={!!current}
                      selected={l.id === selected}
                      focus={context?.focus === l.id}
                      onClick={() => setSelected(l.id === selected ? null : l.id)}
                    />
                  ))}
                  {!context && !live && <RangeEdge>You reached the end of the range</RangeEdge>}
                  <div className="h-16" />
                </>
              )}
            </div>
            <div className="pointer-events-none absolute right-4 bottom-4 flex flex-col gap-1.5">
              <button type="button" aria-label="To the oldest line" onClick={toTop} className={floatBtn}>
                <ArrowUp className="size-4" />
              </button>
              <button type="button" aria-label="To the newest line" onClick={toBottom} className={floatBtn}>
                <ArrowDown className="size-4" />
              </button>
            </div>
          </div>
        )}
        {current && (
          <div className={cn('min-w-0', expanded ? 'flex-1' : 'w-[58%]')}>
            <LogDetail
              log={current}
              meta={{ projectId, environmentId: env.id }}
              permalink={link}
              expanded={expanded}
              onExpand={() => setExpanded((x) => !x)}
              onPrev={index > 0 ? () => setSelected(shown[index - 1].id) : undefined}
              onNext={index < shown.length - 1 ? () => setSelected(shown[index + 1].id) : undefined}
              onClose={() => {
                setSelected(null)
                setExpanded(false)
              }}
              onContext={() => void openContext(current.id)}
            />
          </div>
        )}
      </div>
    </>
  )
}

const floatBtn =
  'pointer-events-auto inline-flex size-9 items-center justify-center rounded-[10px] bg-material text-fg-muted shadow-pop backdrop-blur-xl hover:text-fg'

function RangeEdge({ children }: { children: string }) {
  return (
    <div className="flex items-center gap-3 px-5 py-3 font-sans text-[12px] text-fg-subtle">
      <span className="h-px flex-1 bg-border" />
      {children}
      <span className="h-px flex-1 bg-border" />
    </div>
  )
}

function Placeholder({ title, text }: { title: string; text: string }) {
  return (
    <div className="flex h-full min-h-[320px] flex-col items-center justify-center px-6 text-center font-sans">
      <span className="flex size-14 items-center justify-center rounded-[16px] bg-surface-2 text-fg-muted">
        <ScrollText className="size-6" />
      </span>
      <p className="mt-4 text-[15px] font-semibold">{title}</p>
      <p className="mt-1 max-w-sm text-[13px] text-fg-muted">{text}</p>
    </div>
  )
}

/** A line: time, service, and its message with the fields of structured lines after it. */
function LogRow({
  log,
  compact,
  selected,
  focus,
  onClick,
}: {
  log: LogRecord
  compact: boolean
  selected: boolean
  focus: boolean
  onClick: () => void
}) {
  const error = log.level === 'error'
  const attrs = Object.entries(log.attributes ?? {})
  return (
    <button
      id={`log-${log.id}`}
      type="button"
      onClick={onClick}
      className={cn(
        'relative grid w-full grid-cols-[176px_140px_1fr] gap-4 px-5 py-1.5 text-left transition-colors',
        error ? 'bg-danger-soft/50 hover:bg-danger-soft/70' : 'hover:bg-surface-2/60',
        selected && 'bg-surface-3/70 hover:bg-surface-3/70',
        focus && 'shadow-[inset_0_0_0_1px_var(--accent)]',
      )}
    >
      <span aria-hidden className="absolute inset-y-1 left-2 w-[3px] rounded-full" style={{ background: levelColor[log.level] }} />
      <span className="text-fg-muted tabular-nums">{stamp(log.ts)}</span>
      <span className="truncate text-fg-muted" title={log.service}>
        {log.service}
      </span>
      <span className={cn('min-w-0 break-all', compact ? 'truncate' : 'whitespace-pre-wrap')}>
        {log.message}
        {attrs.map(([k, v]) => (
          <span key={k} className="ml-3">
            <span className="font-semibold text-fg-muted">{k}:</span>{' '}
            <span className="text-fg-subtle">{typeof v === 'string' ? v : JSON.stringify(v)}</span>
          </span>
        ))}
      </span>
    </button>
  )
}
