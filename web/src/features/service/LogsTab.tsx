import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpRight, Pause, Play, RefreshCw, Search } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useRuntimeLogs } from '@/lib/logStreams'
import { LogViewer } from './LogViewer'
import type { ServicePanelContext } from './ServicePanel'

type View = 'output' | 'http'

/**
 * What the service says (its output, from the log store, ADR 0020) and what it is asked (HTTP
 * requests through the edge). The full search across services is the project's Logs page.
 */
export function LogsTab({ ctx }: { ctx: ServicePanelContext }) {
  const [view, setView] = useState<View>('output')
  const hasHTTP = ctx.node.service.kind !== 'database' && ctx.node.domains.length > 0
  const serviceQuery = `@service:${/\s/.test(ctx.node.service.name) ? `"${ctx.node.service.name}"` : ctx.node.service.name}`
  const switcher = hasHTTP ? (
    <div className="flex h-9 shrink-0 items-center rounded-[11px] bg-surface-2 p-0.5" role="tablist" aria-label="Log kind">
      {(
        [
          ['output', 'Output'],
          ['http', 'HTTP'],
        ] as const
      ).map(([id, label]) => (
        <button
          key={id}
          type="button"
          role="tab"
          aria-selected={view === id}
          onClick={() => setView(id)}
          className={cn(
            'h-8 rounded-[9px] px-3 text-[13px] font-medium transition-colors',
            view === id ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg',
          )}
        >
          {label}
        </button>
      ))}
    </div>
  ) : null
  const openInLogs = (
    <Link
      to="/projects/$projectId/logs"
      params={{ projectId: ctx.projectId }}
      search={{ env: ctx.environment.id, q: serviceQuery }}
      title="Open in the project's Logs"
      aria-label="Open in the project's Logs"
      className="inline-flex size-8 shrink-0 items-center justify-center rounded-lg text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg"
    >
      <ArrowUpRight className="size-4" />
    </Link>
  )

  return (
    <div className="flex h-full flex-col px-7 pt-5 pb-5">
      {view === 'output' ? (
        <OutputLog ctx={ctx} lead={switcher} trail={openInLogs} />
      ) : (
        <HTTPLog ctx={ctx} lead={switcher} trail={openInLogs} />
      )}
    </div>
  )
}

function OutputLog({ ctx, lead, trail }: { ctx: ServicePanelContext; lead: ReactNode; trail: ReactNode }) {
  const { service, deployment } = ctx.node
  const [paused, setPaused] = useState(false)
  // The stream starts over when a new deployment comes up, so its first lines show at once.
  const streamKey = deployment?.id ?? 'none'
  const { lines, state, error, retry } = useRuntimeLogs(service.id, ctx.environment.id, streamKey, paused)
  const multiReplica = (ctx.node.replicas?.length ?? 0) > 1

  return (
    <LogViewer
      filename={`${service.name}-logs.txt`}
      lines={lines.map((l, i) => ({
        key: `${l.ts}:${i}`,
        ts: l.ts,
        stream: l.stream === 'system' ? 'system' : 'stdout',
        // Colour by what the line says, not where it was written (Postgres logs to stderr).
        level: l.level === 'error' ? 'error' : l.level === 'warn' ? 'warn' : 'info',
        text: l.line,
        source: multiReplica ? l.source?.replace(/^srv-[^-]+-[0-9a-f]+-/, '#') : undefined,
      }))}
      emptyText={
        state === 'error'
          ? (error ?? 'The log stream is unavailable.')
          : state === 'live'
            ? 'Nothing written yet. New lines appear as the service writes them.'
            : 'Connecting…'
      }
      toolbar={
        <>
          {lead}
          <IconButton
            label={paused ? 'Resume' : 'Pause'}
            onClick={() => setPaused((p) => !p)}
            aria-pressed={paused}
            disabled={state === 'error'}
          >
            {paused ? <Play className="size-4" /> : <Pause className="size-4" />}
          </IconButton>
          {trail}
        </>
      }
      status={
        <span className="flex items-center gap-2">
          {state === 'live' && !paused && (
            <>
              <span className="size-1.5 rounded-full bg-success animate-pulse-dot" aria-hidden /> Live
            </>
          )}
          {state === 'live' && paused && 'Paused · new lines wait until you resume'}
          {state === 'connecting' && 'Connecting…'}
          {state === 'reconnecting' && 'Reconnecting…'}
          {state === 'error' && (
            <>
              <span className="text-danger">{error}</span>
              <Button size="xs" variant="ghost" icon={<RefreshCw className="size-3" />} onClick={retry}>
                Retry
              </Button>
            </>
          )}
        </span>
      }
    />
  )
}

const statusTone = (s: number) => (s >= 500 ? 'text-danger' : s >= 400 ? 'text-warning' : 'text-success')

function HTTPLog({ ctx, lead, trail }: { ctx: ServicePanelContext; lead: ReactNode; trail: ReactNode }) {
  const { service } = ctx.node
  const [filter, setFilter] = useState('')
  const q = useQuery({
    queryKey: ['service', service.id, ctx.environment.id, 'http-logs', 200],
    queryFn: () => api.httpLogs(service.id, ctx.environment.id, 200),
    refetchInterval: 5000,
  })
  const needle = filter.trim().toLowerCase()
  const rows = useMemo(
    () =>
      (q.data?.entries ?? []).filter(
        (e) => !needle || `${e.method} ${e.path} ${e.status} ${e.host}`.toLowerCase().includes(needle),
      ),
    [q.data, needle],
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex items-center gap-2">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
          <input
            aria-label="Filter requests"
            placeholder="Filter by path, method or status"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            className="h-9 w-full rounded-[10px] bg-[var(--field)] pr-3 pl-8.5 text-[13px] shadow-[inset_0_0_0_1px_var(--border-strong)] outline-none placeholder:text-fg-subtle focus:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)]"
          />
        </div>
        {lead}
        {trail}
      </div>
      <div className="min-h-0 flex-1 overflow-auto rounded-[14px] bg-log-bg shadow-[inset_0_0_0_1px_var(--border)]">
        {q.isPending ? (
          <div className="p-4">
            <SkeletonRows rows={6} />
          </div>
        ) : q.isError ? (
          <div className="p-4">
            <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
          </div>
        ) : (
          <table className="w-full font-mono text-[12px]">
            <thead className="sticky top-0 bg-log-bg/95 font-sans text-[11.5px] text-fg-subtle backdrop-blur">
              <tr className="border-b border-border text-left [&>th]:px-4 [&>th]:py-2 [&>th]:font-medium">
                <th>Time</th>
                <th>Method</th>
                <th>Path</th>
                <th className="text-right">Status</th>
                <th className="text-right">Duration</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e, i) => (
                <tr key={`${e.ts}:${i}`} className="hover:bg-surface-2/50 [&>td]:px-4 [&>td]:py-1" title={e.userAgent}>
                  <td className="whitespace-nowrap text-fg-subtle tabular-nums">
                    {new Date(e.ts).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit' })}
                  </td>
                  <td className="text-fg-muted">{e.method}</td>
                  <td className="max-w-0 truncate" title={e.path}>
                    {e.path}
                  </td>
                  <td className={cn('text-right tabular-nums', statusTone(e.status))}>{e.status}</td>
                  <td className="text-right whitespace-nowrap text-fg-muted tabular-nums">{e.durationMs} ms</td>
                </tr>
              ))}
              {rows.length === 0 && (
                <tr>
                  <td colSpan={5} className="px-4 py-16 text-center font-sans text-[13px] text-fg-muted">
                    {needle ? `No requests match “${filter}”.` : 'No requests yet.'}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        )}
      </div>
      <div className="px-1 text-[12px] text-fg-muted">
        {rows.length > 0 ? `Latest ${rows.length} ${rows.length === 1 ? 'request' : 'requests'} · ` : ''}refreshes every 5 s
      </div>
    </div>
  )
}
