import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  Ban,
  CircleCheck,
  Cpu,
  Ellipsis,
  HardDrive,
  KeyRound,
  MemoryStick,
  Network,
  Plus,
  Server,
  Trash2,
  TriangleAlert,
  Truck,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { toast } from 'sonner'
import { Badge, StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { Sparkline } from '@/components/ui/Sparkline'
import { api, errorMessage } from '@/lib/api'
import { bytes, pluralize, relativeTime } from '@/lib/format'
import { keys, useIsOwner, useNodes } from '@/lib/queries'
import type { ClusterNode, DrainResult, NodeJoin } from '@/lib/types'
import { AddNodeDialog, JoinCommand } from './AddNodeDialog'

export function NodesPage() {
  const nodes = useNodes()
  const isOwner = useIsOwner()
  const [adding, setAdding] = useState(false)
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1080px] px-10 pt-12 pb-16">
        <div className="mb-9 flex items-end justify-between gap-6">
          <div>
            <h1 className="text-[28px] leading-tight font-bold">Servers</h1>
            <p className="mt-1 max-w-2xl text-[15px] text-fg-muted">
              The machines your apps run on, joined by an encrypted private network. New services go to the server
              with the most free memory.
            </p>
          </div>
          {isOwner && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdding(true)}>
              Add Server
            </Button>
          )}
        </div>
        {nodes.isPending ? (
          <div className="flex flex-col gap-3" role="status" aria-label="Loading nodes">
            <Skeleton className="h-36 rounded-xl" />
            <Skeleton className="h-36 rounded-xl" />
          </div>
        ) : nodes.isError ? (
          <ErrorState message={errorMessage(nodes.error)} onRetry={() => void nodes.refetch()} />
        ) : nodes.data.length === 0 ? (
          <EmptyState
            icon={<Server className="size-5" />}
            title="No servers yet"
            description="Add a server and run the command it shows on a fresh Ubuntu machine."
            action={isOwner ? <Button variant="primary" onClick={() => setAdding(true)}>Add Server</Button> : undefined}
          />
        ) : (
          <ul className="flex flex-col gap-3">
            {nodes.data.map((n) => (
              <NodeCard key={n.id} node={n} canManage={isOwner} />
            ))}
          </ul>
        )}
      </div>
      <AddNodeDialog open={adding} onOpenChange={setAdding} />
    </div>
  )
}

function NodeCard({ node, canManage }: { node: ClusterNode; canManage: boolean }) {
  const cap = node.capacity ?? {}
  const diskUsed = cap.diskBytes != null && cap.diskFree != null ? cap.diskBytes - cap.diskFree : undefined
  const diskPct = diskUsed != null && cap.diskBytes ? (diskUsed / cap.diskBytes) * 100 : undefined
  const online = node.online
  return (
    <li className="rounded-[14px] bg-surface-2/60 p-5 shadow-card">
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex size-9 items-center justify-center rounded-[12px] bg-surface-2 text-fg-muted">
          <Server className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="truncate text-[15px] font-medium">{node.name}</h2>
            {node.status !== 'pending' && (
            <Badge tone={online ? 'success' : 'danger'}>
              <StatusDot info={{ label: '', tone: online ? 'success' : 'danger', busy: false }} className="size-1.5 [&>span]:size-1.5" />
              {online ? 'Online' : 'Offline'}
            </Badge>
            )}
            {!node.schedulable && <Badge tone="warning">Not taking new services</Badge>}
            {!['online', 'offline', 'pending'].includes(node.status) && <Badge tone="warning">{node.status}</Badge>}
            {node.status === 'pending' && <Badge tone="info">Waiting to join</Badge>}
          </div>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-xs text-fg-muted">
            {node.meshIndex != null && (
              <span className="inline-flex items-center gap-1" title="Mesh address">
                <Network className="size-3" />
                <span className="font-mono">10.127.0.{node.meshIndex}</span>
              </span>
            )}
            {node.meshEndpoint && <span title="WireGuard endpoint">· endpoint <span className="font-mono">{node.meshEndpoint}</span></span>}
            <span>· agent {node.version || 'unknown'}</span>
            {cap.os && <span>· {cap.os}{cap.arch ? ` / ${cap.arch}` : ''}</span>}
            {cap.docker && <span>· Docker {cap.docker}</span>}
          </p>
        </div>
        <div className="text-right text-xs text-fg-muted">
          <p className="text-[13px] font-medium text-fg">{pluralize(node.workloads, 'workload')}</p>
          <p>Last seen {relativeTime(node.lastSeenAt)}</p>
        </div>
        {canManage && <NodeActions node={node} />}
      </div>
      <dl className="mt-4 grid grid-cols-4 gap-3">
        <Stat
          icon={<Cpu className="size-3.5" />}
          label="CPU"
          value={cap.cpus != null ? `${(cap.cpuPercent ?? 0).toFixed(0)}% of ${cap.cpus} cores` : '—'}
          pct={cap.cpuPercent}
        />
        <Stat
          icon={<MemoryStick className="size-3.5" />}
          label="Memory"
          value={cap.memoryUsed ? `${bytes(cap.memoryUsed)} of ${bytes(cap.memoryBytes)}` : bytes(cap.memoryBytes)}
          pct={cap.memoryUsed && cap.memoryBytes ? (cap.memoryUsed / cap.memoryBytes) * 100 : undefined}
        />
        <Stat
          icon={<HardDrive className="size-3.5" />}
          label="Disk"
          value={cap.diskBytes ? `${bytes(cap.diskFree)} free of ${bytes(cap.diskBytes)}` : '—'}
          pct={diskPct}
        />
        <Stat icon={<Activity className="size-3.5" />} label="Load (1 min)" value={cap.load1 != null ? cap.load1.toFixed(2) : '—'} />
      </dl>
      {node.status !== 'pending' && <NodeHistory nodeId={node.id} />}
    </li>
  )
}

function Stat({ icon, label, value, pct }: { icon: React.ReactNode; label: string; value: string; pct?: number }) {
  return (
    <div className="rounded-[12px] bg-surface-2/60 px-3 py-2.5">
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

type Dialog = 'drain' | 'remove' | 'token' | null

function NodeActions({ node }: { node: ClusterNode }) {
  const qc = useQueryClient()
  const [dialog, setDialog] = useState<Dialog>(null)
  const [drained, setDrained] = useState<DrainResult | null>(null)
  const [join, setJoin] = useState<NodeJoin | null>(null)
  const openingDialog = useRef(false)
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.nodes })
  const open = (d: Dialog) => {
    openingDialog.current = true
    setDialog(d)
  }

  const cordon = useMutation({
    mutationFn: (schedulable: boolean) => api.updateNode(node.id, { schedulable }),
    onSuccess: (n) => {
      toast.success(n.schedulable ? `${n.name} accepts new services again` : `${n.name} cordoned`)
      refresh()
    },
  })
  const drain = useMutation({
    mutationFn: () => api.drainNode(node.id),
    meta: { silent: true },
    onSuccess: (res) => {
      setDrained(res)
      refresh()
      void qc.invalidateQueries({ queryKey: ['canvas'] })
    },
  })
  const token = useMutation({
    mutationFn: () => api.rotateNodeToken(node.id),
    meta: { silent: true },
    onSuccess: (res) => setJoin(res),
  })
  const remove = useMutation({
    mutationFn: () => api.deleteNode(node.id),
    meta: { silent: true },
    onSuccess: () => {
      setDialog(null)
      toast.success(`${node.name} removed`)
      refresh()
    },
  })
  const close = () => {
    setDialog(null)
    setDrained(null)
    setJoin(null)
    drain.reset()
    token.reset()
    remove.reset()
  }

  return (
    <>
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label={`Actions for ${node.name}`} tooltip={false}>
            <Ellipsis className="size-4" />
          </IconButton>
        </MenuTrigger>
        <MenuContent
          onCloseAutoFocus={(e) => {
            if (openingDialog.current) e.preventDefault()
            openingDialog.current = false
          }}
        >
          {node.schedulable ? (
            <MenuItem icon={<Ban />} onSelect={() => cordon.mutate(false)}>
              Stop Taking New Services
            </MenuItem>
          ) : (
            <MenuItem icon={<CircleCheck />} onSelect={() => cordon.mutate(true)}>
              Take New Services
            </MenuItem>
          )}
          <MenuItem icon={<Truck />} onSelect={() => open('drain')}>
            Move Services Away…
          </MenuItem>
          <MenuItem icon={<KeyRound />} onSelect={() => open('token')}>
            New Join Token…
          </MenuItem>
          <MenuSeparator />
          <MenuItem icon={<Trash2 />} danger onSelect={() => open('remove')}>
            Remove Server…
          </MenuItem>
        </MenuContent>
      </MenuRoot>

      {/* Drain: confirm, then show what happened. */}
      {drained ? (
        <DialogRoot open={dialog === 'drain'} onOpenChange={(o) => !o && close()}>
          <DialogContent title={`${node.name} drained`} description="No new services will be placed on this server." size="lg">
            <DrainSummary result={drained} />
            <DialogFooter>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </DialogContent>
        </DialogRoot>
      ) : (
        <ConfirmDialog
          open={dialog === 'drain'}
          onOpenChange={(o) => !o && close()}
          title={`Drain ${node.name}?`}
          description="The node is cordoned. Stateless services running on it are redeployed on other nodes. Services with volumes stay put and must be moved one by one from their Settings, so their data is copied safely."
          confirmLabel="Drain node"
          loading={drain.isPending}
          onConfirm={() => drain.mutate()}
        >
          {drain.error && <ErrorState message={errorMessage(drain.error)} />}
        </ConfirmDialog>
      )}

      {/* New join token: confirm, then show the command once. */}
      {join ? (
        <DialogRoot open={dialog === 'token'} onOpenChange={(o) => !o && close()}>
          <DialogContent title={`New join command for ${node.name}`} size="xl">
            <JoinCommand join={join} />
            <DialogFooter>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </DialogContent>
        </DialogRoot>
      ) : (
        <ConfirmDialog
          open={dialog === 'token'}
          onOpenChange={(o) => !o && close()}
          title={`Issue a new join token for ${node.name}?`}
          description="Use this after reinstalling the server. The current token stops working immediately; the agent on the old installation will be disconnected."
          confirmLabel="Issue new token"
          loading={token.isPending}
          onConfirm={() => token.mutate()}
        >
          {token.error && <ErrorState message={errorMessage(token.error)} />}
        </ConfirmDialog>
      )}

      <ConfirmDialog
        open={dialog === 'remove'}
        onOpenChange={(o) => !o && close()}
        title={`Remove ${node.name}?`}
        description="The node leaves the installation and its token stops working. A node that still runs services or holds volumes cannot be removed: drain it and move its databases first."
        confirmLabel="Remove node"
        confirmText={node.name}
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      >
        {remove.error && <ErrorState message={errorMessage(remove.error)} />}
      </ConfirmDialog>
    </>
  )
}

function DrainSummary({ result }: { result: DrainResult }) {
  return (
    <div className="flex flex-col gap-3 text-[13px]">
      <div>
        <p className="font-medium">Redeployed on other nodes</p>
        {result.moved.length ? (
          <ul className="mt-1 list-disc pl-5 text-fg-muted">
            {result.moved.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        ) : (
          <p className="mt-1 text-fg-muted">No stateless services were running here.</p>
        )}
      </div>
      {result.needsVolumeMove.length > 0 && (
        <div className="rounded-lg bg-warning-soft px-3 py-2.5">
          <p className="flex items-center gap-1.5 font-medium text-warning">
            <TriangleAlert className="size-3.5" /> Still on this node (they have volumes)
          </p>
          <ul className="mt-1 list-disc pl-5 text-fg-muted">
            {result.needsVolumeMove.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
          <p className="mt-1.5 text-xs text-fg-muted">Open each service → Settings → Node → Move to… to copy its volume to another node.</p>
        </div>
      )}
    </div>
  )
}

function NodeHistory({ nodeId }: { nodeId: string }) {
  const history = useQuery({ queryKey: ['node', nodeId, 'metrics', '24h'], queryFn: () => api.nodeMetrics(nodeId, '24h'), refetchInterval: 60_000 })
  const pts = history.data?.points ?? []
  const pct = (used: number, total: number) => (total ? (used / total) * 100 : 0)
  return (
    <div className="mt-4 grid grid-cols-3 gap-4">
      <Sparkline label="CPU, last 24 h" value="%" points={pts.map((p) => p.cpuPercent)} max={100} format={(v) => `${v.toFixed(0)}%`} />
      <Sparkline
        label="Memory, last 24 h"
        value="%"
        points={pts.map((p) => pct(p.memoryBytes, p.memoryTotal))}
        max={100}
        format={(v) => `${v.toFixed(0)}%`}
      />
      <Sparkline
        label="Disk used, last 24 h"
        value="%"
        points={pts.map((p) => (p.diskTotal ? pct(p.diskTotal - (p.diskFree ?? 0), p.diskTotal) : 0))}
        max={100}
        format={(v) => `${v.toFixed(0)}%`}
      />
    </div>
  )
}
