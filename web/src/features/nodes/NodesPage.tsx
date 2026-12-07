import { Cpu, HardDrive, MemoryStick, Server } from 'lucide-react'
import { Badge, StatusDot } from '@/components/ui/Badge'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { bytes, pluralize, relativeTime } from '@/lib/format'
import { useNodes } from '@/lib/queries'
import type { ClusterNode } from '@/lib/types'

export function NodesPage() {
  const nodes = useNodes()
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-6xl px-8 py-10">
        <div className="mb-8">
          <h1 className="text-2xl font-semibold tracking-tight">Nodes</h1>
          <p className="mt-1 text-[13px] text-fg-muted">Machines running the Servera agent. Workloads are scheduled onto them.</p>
        </div>
        {nodes.isPending ? (
          <div className="flex flex-col gap-3" role="status" aria-label="Loading nodes">
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
          </div>
        ) : nodes.isError ? (
          <ErrorState message={errorMessage(nodes.error)} onRetry={() => void nodes.refetch()} />
        ) : nodes.data.length === 0 ? (
          <EmptyState
            icon={<Server className="size-5" />}
            title="No nodes registered"
            description="Install the Servera agent on a machine and join it with a node token. See docs/ for the installation guide."
          />
        ) : (
          <ul className="flex flex-col gap-3">
            {nodes.data.map((n) => (
              <NodeCard key={n.id} node={n} />
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

function NodeCard({ node }: { node: ClusterNode }) {
  const cap = node.capacity ?? {}
  const diskUsed = cap.diskBytes != null && cap.diskFree != null ? cap.diskBytes - cap.diskFree : undefined
  const diskPct = diskUsed != null && cap.diskBytes ? (diskUsed / cap.diskBytes) * 100 : undefined
  const online = node.online
  return (
    <li className="rounded-xl border border-border bg-surface p-5 shadow-card">
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex size-9 items-center justify-center rounded-lg border border-border bg-surface-2 text-fg-muted">
          <Server className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h2 className="truncate text-[15px] font-medium">{node.name}</h2>
            <Badge tone={online ? 'success' : 'danger'}>
              <StatusDot info={{ label: '', tone: online ? 'success' : 'danger', busy: false }} className="size-1.5 [&>span]:size-1.5" />
              {online ? 'Online' : 'Offline'}
            </Badge>
            {node.status !== 'online' && node.status !== 'offline' && <Badge tone="warning">{node.status}</Badge>}
          </div>
          <p className="mt-0.5 text-xs text-fg-muted">
            {node.address || 'no address'} · agent {node.version || 'unknown'}
            {cap.os ? ` · ${cap.os}` : ''}
            {cap.arch ? ` / ${cap.arch}` : ''}
            {cap.docker ? ` · Docker ${cap.docker}` : ''}
          </p>
        </div>
        <div className="text-right text-xs text-fg-muted">
          <p className="text-[13px] font-medium text-fg">{pluralize(node.workloads, 'workload')}</p>
          <p>Last seen {relativeTime(node.lastSeenAt)}</p>
        </div>
      </div>
      <dl className="mt-4 grid grid-cols-3 gap-3">
        <Stat icon={<Cpu className="size-3.5" />} label="CPU" value={cap.cpus != null ? `${cap.cpus} cores` : '—'} />
        <Stat icon={<MemoryStick className="size-3.5" />} label="Memory" value={bytes(cap.memoryBytes)} />
        <Stat
          icon={<HardDrive className="size-3.5" />}
          label="Disk"
          value={cap.diskBytes ? `${bytes(diskUsed)} / ${bytes(cap.diskBytes)}` : '—'}
          pct={diskPct}
        />
      </dl>
    </li>
  )
}

function Stat({ icon, label, value, pct }: { icon: React.ReactNode; label: string; value: string; pct?: number }) {
  return (
    <div className="rounded-lg border border-border bg-bg-subtle px-3 py-2.5">
      <dt className="flex items-center gap-1.5 text-xs text-fg-muted">
        {icon}
        {label}
      </dt>
      <dd className="mt-1 text-[13px] font-medium tabular-nums">{value}</dd>
      {pct != null && (
        <div
          className="mt-2 h-1 overflow-hidden rounded-full bg-surface-3"
          role="progressbar"
          aria-label={`${label} used`}
          aria-valuenow={Math.round(pct)}
          aria-valuemin={0}
          aria-valuemax={100}
        >
          <div className={pct > 90 ? 'h-full bg-danger' : 'h-full bg-accent'} style={{ width: `${pct}%` }} />
        </div>
      )}
    </div>
  )
}
