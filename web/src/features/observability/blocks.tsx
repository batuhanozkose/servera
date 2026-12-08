import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { levelColor } from '@/features/logs/logFormat'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { bytes, clockTime } from '@/lib/format'
import type { DashboardBlock, ObsMetric } from '@/lib/types'
import { type BlockContext, formats, RANGES, refetch } from './catalog'
import { TimeChart } from './TimeChart'

/** The body of a block: its chart, table or figures. */
export function BlockBody({ block, ctx, height }: { block: DashboardBlock; ctx: BlockContext; height?: number }) {
  if (block.kind === 'usage') return <UsageBlock ctx={ctx} />
  if (block.kind === 'logs') return <LogsBlock block={block} ctx={ctx} />
  if (block.kind === 'http_logs') return <HTTPLogsBlock block={block} ctx={ctx} />
  return <ChartBlock metric={block.kind} services={block.services} ctx={ctx} height={height} />
}

function ChartBlock({ metric, services, ctx, height }: { metric: ObsMetric; services?: string[]; ctx: BlockContext; height?: number }) {
  const q = useQuery({
    queryKey: ['observability', ctx.projectId, ctx.envId, metric, ctx.range, services?.join(',') ?? ''],
    queryFn: () => api.observability(ctx.projectId, ctx.envId, metric, ctx.range, services),
    refetchInterval: refetch(ctx.live),
  })
  if (q.isPending) return <div className="animate-pulse rounded-[12px] bg-surface-2/60" style={{ height: height ?? 220 }} />
  if (q.isError) return <p className="py-10 text-center text-[13px] text-danger">Could not load this chart.</p>
  return (
    <>
      <TimeChart
        times={q.data.times}
        series={q.data.series.map((s) => ({ ...s, slot: ctx.slotOf(s.id) }))}
        format={formats[metric]}
        height={height}
        integer={metric === 'requests'}
      />
      {q.data.warnings.length > 0 && <p className="mt-2 text-[11.5px] text-warning">{q.data.warnings[0]}</p>}
    </>
  )
}

function UsageBlock({ ctx }: { ctx: BlockContext }) {
  const q = useQuery({
    queryKey: ['observability-usage', ctx.projectId, ctx.envId, ctx.range],
    queryFn: () => api.environmentUsage(ctx.projectId, ctx.envId, ctx.range),
    refetchInterval: refetch(ctx.live),
  })
  const u = q.data
  const range = RANGES.find((r) => r.id === ctx.range)?.label.replace('Last ', 'last ') ?? ''
  const tiles: Array<{ label: string; value: string; note?: string }> = u
    ? [
        { label: 'CPU in use', value: formats.cpu(u.cpu) },
        { label: 'Memory in use', value: bytes(u.memoryBytes, 1) },
        { label: 'Volumes', value: bytes(u.diskBytes, 1) },
        { label: 'Network egress', value: bytes(u.egressBytes, 1), note: range },
        { label: 'HTTP requests', value: formats.requests(u.requests), note: range },
        { label: '5xx rate', value: u.requests ? formats.errors(u.errors) : '–', note: range },
      ]
    : []
  return (
    <div className="flex flex-col gap-3">
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
        {(u ? tiles : Array.from({ length: 6 }, () => null)).map((t, i) => (
          <div key={i} className="flex min-h-[92px] flex-col justify-center rounded-[14px] bg-surface-2/60 px-4 py-3">
            {t ? (
              <>
                <p className="text-[12px] text-fg-muted">{t.label}</p>
                <p className="mt-1 text-[24px] leading-tight font-semibold tabular-nums">{t.value}</p>
                {t.note && <p className="mt-0.5 text-[11px] text-fg-subtle">{t.note}</p>}
              </>
            ) : (
              <span className="h-10 animate-pulse rounded-md bg-surface-3/50" />
            )}
          </div>
        ))}
      </div>
      {u && (
        <p className="pl-1 text-[12px] text-fg-muted">
          {u.running} of {u.services} services running
        </p>
      )}
    </div>
  )
}

function Table({ children, empty }: { children: ReactNode; empty: boolean }) {
  return (
    <div className="max-h-[300px] overflow-y-auto rounded-[12px] bg-surface-2/50 font-mono text-[12px]">
      {empty ? <p className="px-4 py-10 text-center font-sans text-[13px] text-fg-subtle">Nothing here in this range</p> : children}
    </div>
  )
}

/** The services' recent lines from the log store (ADR 0020), newest first, linking to Logs. */
function LogsBlock({ block, ctx }: { block: DashboardBlock; ctx: BlockContext }) {
  const query = [block.errorsOnly ? '@level:error' : '', block.query ?? ''].filter(Boolean).join(' ')
  const q = useQuery({
    queryKey: ['observability-logs', ctx.projectId, ctx.envId, block.services?.join(','), query, ctx.range],
    queryFn: () => api.logs(ctx.projectId, ctx.envId, { q: query, from: ctx.range, services: block.services, limit: 150 }),
    refetchInterval: refetch(ctx.live),
  })
  if (q.isPending) return <div className="h-[220px] animate-pulse rounded-[12px] bg-surface-2/60" />
  if (q.isError) return <p className="py-10 text-center text-[13px] text-danger">Could not read the logs.</p>
  const entries = [...q.data.entries].reverse()
  return (
    <div className="flex flex-col gap-2.5">
      <Table empty={entries.length === 0}>
        <ul className="divide-y divide-border">
          {entries.map((e) => {
            const bad = e.level === 'error'
            return (
              <li key={e.id} className={cn('flex gap-3 px-3 py-1.5', bad && 'bg-danger-soft/60')}>
                <span aria-hidden className="w-[3px] shrink-0 rounded-full" style={{ background: levelColor[e.level] }} />
                <span className="shrink-0 text-fg-subtle tabular-nums">{clockTime(e.ts)}</span>
                <span className="w-24 shrink-0 truncate font-sans text-fg-muted">{e.service}</span>
                <span className="min-w-0 flex-1 break-all whitespace-pre-wrap">
                  {e.message}
                  {Object.entries(e.attributes ?? {}).map(([k, v]) => (
                    <span key={k} className="ml-2 text-fg-subtle">
                      {k}={typeof v === 'string' ? v : JSON.stringify(v)}
                    </span>
                  ))}
                </span>
              </li>
            )
          })}
        </ul>
      </Table>
      <Link
        to="/projects/$projectId/logs"
        params={{ projectId: ctx.projectId }}
        search={{ env: ctx.envId, q: query || undefined, from: ctx.range }}
        className="flex h-9 items-center justify-center gap-1.5 rounded-[10px] text-[13px] font-medium shadow-[inset_0_0_0_1px_var(--border)] hover:bg-surface-2"
      >
        Open in Logs <ArrowUpRight className="size-3.5" />
      </Link>
    </div>
  )
}

function statusTone(status: number) {
  if (status >= 500) return 'text-danger'
  if (status >= 400) return 'text-warning'
  return 'text-success'
}

function HTTPLogsBlock({ block, ctx }: { block: DashboardBlock; ctx: BlockContext }) {
  const q = useQuery({
    queryKey: ['observability-http-logs', ctx.projectId, ctx.envId, block.services?.join(','), block.status, ctx.range],
    queryFn: () =>
      api.observabilityHTTPLogs(ctx.projectId, ctx.envId, {
        services: block.services,
        status: block.status,
        since: ctx.range,
        limit: 150,
      }),
    refetchInterval: refetch(ctx.live),
  })
  if (q.isPending) return <div className="h-[220px] animate-pulse rounded-[12px] bg-surface-2/60" />
  if (q.isError) return <p className="py-10 text-center text-[13px] text-danger">Could not read the HTTP logs.</p>
  return (
    <Table empty={q.data.entries.length === 0}>
      <ul className="divide-y divide-border">
        {q.data.entries.map((e, i) => (
          <li key={i} className="flex gap-3 px-3 py-1.5">
            <span className="shrink-0 text-fg-subtle tabular-nums">{clockTime(e.ts)}</span>
            <span className={cn('w-8 shrink-0 font-semibold tabular-nums', statusTone(e.status))}>{e.status}</span>
            <span className="w-12 shrink-0 text-fg-muted">{e.method}</span>
            <span className="min-w-0 flex-1 truncate" title={`${e.host}${e.path}`}>
              {e.path}
            </span>
            <span className="shrink-0 text-fg-subtle tabular-nums">{formats.latency(e.durationMs)}</span>
            <span className="w-24 shrink-0 truncate text-right font-sans text-fg-muted">{e.service}</span>
          </li>
        ))}
      </ul>
    </Table>
  )
}

