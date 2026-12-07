import { Activity } from 'lucide-react'
import { Badge } from '@/components/ui/Badge'
import { EmptyState } from '@/components/ui/EmptyState'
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
      <div className="grid grid-cols-3 gap-3">
        <Summary label="CPU" value={percent(ctx.node.cpuPercent)} hint={cpus ? `limit ${cpus} vCPU` : 'no limit'} />
        <Summary label="Memory" value={megabytes(ctx.node.memoryMB)} hint={limitMB ? `limit ${megabytes(limitMB)}` : 'no limit'} />
        <Summary
          label="Restarts"
          value={String(replicas.reduce((n, r) => n + r.restarts, 0))}
          hint={`${replicas.length} ${replicas.length === 1 ? 'replica' : 'replicas'}`}
        />
      </div>
      <p className="text-xs text-fg-subtle">
        History is collected in your browser while this panel is open (every 3 seconds).
      </p>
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
