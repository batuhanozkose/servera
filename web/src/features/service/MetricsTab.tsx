import { useQuery } from '@tanstack/react-query'
import { Activity } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/Badge'
import { EmptyState } from '@/components/ui/EmptyState'
import { Sparkline } from '@/components/ui/Sparkline'
import { api } from '@/lib/api'
import { bytes, megabytes, percent, relativeTime } from '@/lib/format'
import type { WorkloadStatus } from '@/lib/types'
import type { Sample } from './metricsHistory'
import type { ServicePanelContext } from './ServicePanel'

export function MetricsTab({ ctx }: { ctx: ServicePanelContext }) {
  const replicas = ctx.node.replicas ?? []
  const limitMB = ctx.node.config.deploy.resources.memoryMB
  const cpus = ctx.node.config.deploy.resources.cpus

  if (!replicas.length) {
    return (
      <div className="p-5">
        <EmptyState
          icon={<Activity className="size-5" />}
          title="No running replicas"
          description="Metrics appear while the service is running. Deploy it to start collecting."
        />
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4 p-5">
      {ctx.node.domains.length > 0 && <HTTPSection ctx={ctx} />}
      <div className="grid grid-cols-3 gap-3">
        <Summary label="CPU" value={percent(ctx.node.cpuPercent)} hint={cpus ? `limit ${cpus} vCPU` : 'no limit'} />
        <Summary label="Memory" value={megabytes(ctx.node.memoryMB)} hint={limitMB ? `limit ${megabytes(limitMB)}` : 'no limit'} />
        <Summary
          label="Restarts"
          value={String(replicas.reduce((n, r) => n + r.restarts, 0))}
          hint={`${replicas.length} ${replicas.length === 1 ? 'replica' : 'replicas'}`}
        />
      </div>
      <ServiceHistory ctx={ctx} />
      <p className="text-xs text-fg-subtle">Live, per replica (sampled every 3 seconds while this panel is open):</p>
      <ul className="flex flex-col gap-3">
        {replicas.map((r, i) => (
          <ReplicaCard key={r.name} index={i} replica={r} samples={ctx.history[r.name] ?? []} limitMB={limitMB} />
        ))}
      </ul>
    </div>
  )
}

function Summary({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="rounded-lg border border-border bg-bg-subtle px-3 py-2.5">
      <p className="text-xs text-fg-muted">{label}</p>
      <p className="mt-0.5 text-lg font-semibold tabular-nums">{value}</p>
      <p className="text-[11px] text-fg-subtle">{hint}</p>
    </div>
  )
}

const stateTone = { healthy: 'success', starting: 'info', exited: 'neutral', failed: 'danger' } as const

function ReplicaCard({
  index,
  replica: r,
  samples,
  limitMB,
}: {
  index: number
  replica: WorkloadStatus
  samples: Sample[]
  limitMB?: number
}) {
  const tone = stateTone[r.state as keyof typeof stateTone] ?? 'neutral'
  return (
    <li className="rounded-lg border border-border bg-surface p-3.5">
      <div className="mb-3 flex items-center gap-2 text-[13px]">
        <span className="font-medium">Replica {index + 1}</span>
        <Badge tone={tone}>{r.state}</Badge>
        {r.oomKilled && <Badge tone="danger">OOM killed</Badge>}
        <span className="ml-auto text-xs text-fg-muted">
          {r.restarts} {r.restarts === 1 ? 'restart' : 'restarts'} · up since {relativeTime(r.startedAt)}
        </span>
      </div>
      {r.detail && <p className="mb-2 text-xs text-fg-muted">{r.detail}</p>}
      <div className="grid grid-cols-2 gap-4">
        <Chart label="CPU" value={percent(r.cpuPercent)} points={samples.map((s) => s.cpu)} format={(v) => percent(v)} />
        <Chart
          label="Memory"
          value={bytes(r.memoryBytes)}
          points={samples.map((s) => s.memMB)}
          max={limitMB}
          format={(v) => megabytes(v)}
        />
      </div>
    </li>
  )
}

function Chart({
  label,
  value,
  points,
  max,
  format,
}: {
  label: string
  value: string
  points: number[]
  max?: number
  format: (v: number) => string
}) {
  const W = 280
  const H = 56
  const peak = Math.max(max ?? 0, Math.max(...points, 0) * 1.25, 0.0001)
  const step = points.length > 1 ? W / (points.length - 1) : W
  const xy = points.map((p, i) => [i * step, H - (p / peak) * (H - 4) - 2] as const)
  const line = xy.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
  const area = xy.length ? `${line} L${xy[xy.length - 1][0].toFixed(1)},${H} L0,${H} Z` : ''
  const hi = points.length ? Math.max(...points) : 0
  return (
    <figure>
      <figcaption className="mb-1 flex items-baseline justify-between text-xs">
        <span className="text-fg-muted">{label}</span>
        <span className="font-medium tabular-nums">{value}</span>
      </figcaption>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="h-14 w-full overflow-visible rounded-md bg-bg-subtle"
        role="img"
        aria-label={`${label} over the last ${points.length} samples, peak ${format(hi)}`}
      >
        {points.length > 1 ? (
          <>
            <path d={area} className="fill-accent/15" />
            <path d={line} className="fill-none stroke-accent" strokeWidth={1.5} vectorEffect="non-scaling-stroke" />
          </>
        ) : (
          <text x={W / 2} y={H / 2 + 4} textAnchor="middle" className="fill-fg-subtle text-[10px]">
            collecting…
          </text>
        )}
      </svg>
      <p className="mt-1 text-[11px] text-fg-subtle">peak {format(hi)}</p>
    </figure>
  )
}

// ---- HTTP (edge access logs) ------------------------------------------------------------------

const WINDOWS = [
  { label: '1h', value: '1h' },
  { label: '6h', value: '6h' },
  { label: '24h', value: '24h' },
] as const

function ms(v: number) {
  return v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`
}

function HTTPSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const [since, setSince] = useState<string>('1h')
  const metrics = useQuery({
    queryKey: ['service', service.id, envId, 'http-metrics', since],
    queryFn: () => api.httpMetrics(service.id, envId, since),
    refetchInterval: 30_000,
  })
  const recent = useQuery({
    queryKey: ['service', service.id, envId, 'http-logs'],
    queryFn: () => api.httpLogs(service.id, envId, 25),
    refetchInterval: 10_000,
  })
  const m = metrics.data
  const pts = m?.points ?? []
  return (
    <section className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-3.5" aria-label="HTTP traffic">
      <div className="flex items-center gap-2">
        <h3 className="text-[13px] font-medium">HTTP traffic</h3>
        <span className="text-xs text-fg-subtle">from the edge proxy</span>
        <div className="ml-auto flex gap-1" role="group" aria-label="Time window">
          {WINDOWS.map((w) => (
            <button
              key={w.value}
              type="button"
              onClick={() => setSince(w.value)}
              aria-pressed={since === w.value}
              className={`rounded px-2 py-0.5 text-xs ${since === w.value ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg'}`}
            >
              {w.label}
            </button>
          ))}
        </div>
      </div>
      <div className="grid grid-cols-3 gap-3">
        <Summary label="Requests" value={String(m?.summary.requests ?? 0)} hint={`last ${since}`} />
        <Summary
          label="Error rate (5xx)"
          value={m && m.summary.requests ? `${(m.summary.errorRate * 100).toFixed(2)}%` : '–'}
          hint={m ? `${m.summary.status4xx} 4xx · ${m.summary.status5xx} 5xx` : ''}
        />
        <Summary
          label="Response time p95"
          value={m && m.summary.requests ? ms(m.summary.p95Ms) : '–'}
          hint={m && m.summary.requests ? `p50 ${ms(m.summary.p50Ms)} · p99 ${ms(m.summary.p99Ms)}` : ''}
        />
      </div>
      <div className="grid grid-cols-3 gap-4">
        <Chart label="Requests" value={`per ${m?.step ?? '1m'}`} points={pts.map((p) => p.requests)} format={(v) => String(Math.round(v))} />
        <Chart label="5xx rate" value="%" points={pts.map((p) => p.errorRate * 100)} format={(v) => `${v.toFixed(1)}%`} />
        <Chart label="p95" value="ms" points={pts.map((p) => p.p95Ms)} format={ms} />
      </div>
      {recent.data && recent.data.entries.length > 0 && (
        <div>
          <p className="mb-1 text-xs text-fg-muted">Recent requests</p>
          <ul className="max-h-56 overflow-auto rounded-md bg-log-bg font-mono text-[11.5px] leading-5">
            {recent.data.entries.map((e) => (
              <li key={`${e.ts}-${e.requestId}`} className="flex gap-2 px-2 whitespace-nowrap">
                <span className="text-fg-subtle">{new Date(e.ts).toLocaleTimeString()}</span>
                <span className="w-12">{e.method}</span>
                <span className={e.status >= 500 ? 'text-danger' : e.status >= 400 ? 'text-warning' : 'text-success'}>{e.status}</span>
                <span className="truncate">{e.path}</span>
                <span className="ml-auto text-fg-subtle">{ms(e.durationMs)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <p className="text-[11px] text-fg-subtle">
        Kept in memory on each server for 24 hours (the last 5,000 requests per service). Search them with{' '}
        <code>servera logs --http</code>.
      </p>
    </section>
  )
}

// ---- stored history ---------------------------------------------------------------------------

const HISTORY_WINDOWS = ['1h', '6h', '24h', '7d'] as const

function ServiceHistory({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const [since, setSince] = useState<string>('24h')
  const history = useQuery({
    queryKey: ['service', service.id, envId, 'metrics', since],
    queryFn: () => api.serviceMetrics(service.id, envId, since === '7d' ? '168h' : since),
    refetchInterval: 60_000,
  })
  const pts = history.data?.points ?? []
  const limit = pts.find((p) => p.memoryTotal > 0)?.memoryTotal
  return (
    <section className="rounded-lg border border-border bg-surface p-3.5" aria-label="Resource history">
      <div className="mb-3 flex items-center gap-2">
        <h3 className="text-[13px] font-medium">History</h3>
        <span className="text-xs text-fg-subtle">sampled every minute, kept 7 days</span>
        <div className="ml-auto flex gap-1" role="group" aria-label="Time window">
          {HISTORY_WINDOWS.map((w) => (
            <button
              key={w}
              type="button"
              onClick={() => setSince(w)}
              aria-pressed={since === w}
              className={`rounded px-2 py-0.5 text-xs ${since === w ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg'}`}
            >
              {w}
            </button>
          ))}
        </div>
      </div>
      <div className="grid grid-cols-2 gap-4">
        <Sparkline label="CPU (all replicas)" value={`per ${history.data?.step ?? '1m'}`} points={pts.map((p) => p.cpuPercent)} format={(v) => percent(v)} />
        <Sparkline
          label="Memory (all replicas)"
          value={limit ? `limit ${bytes(limit)}` : 'no limit'}
          points={pts.map((p) => p.memoryBytes / (1 << 20))}
          max={limit ? limit / (1 << 20) : undefined}
          format={(v) => megabytes(v)}
        />
      </div>
    </section>
  )
}
