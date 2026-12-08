import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  Position,
  ReactFlow,
  useNodesInitialized,
  useNodesState,
  useReactFlow,
  type EdgeTypes,
  type Node,
  type NodeProps,
  type NodeTypes,
} from '@xyflow/react'
import { Globe, HardDrive, Plus, Server } from 'lucide-react'
import { memo, useEffect, useMemo, useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { serviceKindLabel } from '@/lib/serviceKind'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { cn } from '@/lib/cn'
import { bytes, megabytes, percent } from '@/lib/format'
import { useNodes, useUpdateService } from '@/lib/queries'
import { pendingChanges } from '@/lib/pending'
import { serviceStatusInfo } from '@/lib/status'
import type { CanvasService, Connection } from '@/lib/types'
import { layoutPositions, NODE_WIDTH } from './canvasLayout'
import { ConnectionEdge, type ConnectionEdgeType, type ConnectionState } from './ConnectionEdge'

/** nodeName is set only when the installation has more than one node. */
type ServiceNodeData = { item: CanvasService; nodeName?: string; dimmed: boolean; linked: boolean }
type ServiceNodeType = Node<ServiceNodeData, 'service'>

export function ProjectCanvas({
  projectId,
  services,
  connections,
  selectedId,
  onSelect,
  onCreate,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
  connections: Connection[]
  selectedId: string | undefined
  onSelect: (id: string | undefined) => void
  onCreate: () => void
}) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ServiceNodeType>([])
  const update = useUpdateService(projectId)
  const positions = useMemo(() => layoutPositions(services), [services])
  const clusterNodes = useNodes(10_000)
  const nodeNames = useMemo(() => {
    const list = clusterNodes.data ?? []
    return list.length > 1 ? new Map(list.map((n) => [n.id, n.name])) : null
  }, [clusterNodes.data])

  const [hoveredId, setHoveredId] = useState<string | undefined>()
  // The service whose connections are lit: the selected one, or the one under the pointer.
  const focusId = selectedId ?? hoveredId
  const neighbours = useMemo(() => {
    const set = new Set<string>()
    if (!selectedId) return set
    for (const c of connections) {
      if (c.from === selectedId) set.add(c.to)
      if (c.to === selectedId) set.add(c.from)
    }
    return set
  }, [connections, selectedId])
  const ids = useMemo(() => new Set(services.map((s) => s.service.id)), [services])
  const edges = useMemo<ConnectionEdgeType[]>(
    () =>
      connections
        .filter((c) => ids.has(c.from) && ids.has(c.to))
        .map((c) => {
          const touches = focusId !== undefined && (c.from === focusId || c.to === focusId)
          const state: ConnectionState = touches ? 'active' : selectedId ? 'faded' : 'idle'
          const from = services.find((s) => s.service.id === c.from)?.service.name ?? ''
          const to = services.find((s) => s.service.id === c.to)?.service.name ?? ''
          return {
            id: `${c.from}->${c.to}`,
            type: 'connection' as const,
            source: c.from,
            target: c.to,
            selectable: false,
            focusable: false,
            zIndex: touches ? 1 : 0,
            ariaLabel: `${from} uses ${to} (${c.keys.join(', ')})`,
            data: { keys: c.keys, state },
          }
        }),
    [connections, ids, focusId, selectedId, services],
  )

  // Merge fresh server data into the controlled nodes without disturbing a drag in progress.
  useEffect(() => {
    setNodes((prev) => {
      const byId = new Map(prev.map((n) => [n.id, n]))
      return services.map((item) => {
        const id = item.service.id
        const existing = byId.get(id)
        const serverPos = positions.get(id) ?? { x: 0, y: 0 }
        const keepLocal = existing && (existing.dragging || update.isPending)
        return {
          id,
          type: 'service' as const,
          position: keepLocal ? existing.position : serverPos,
          data: {
            item,
            nodeName: item.deployment?.nodeId ? nodeNames?.get(item.deployment.nodeId) : undefined,
            // A selected service's neighbours stay readable: the connection is the point.
            dimmed: !!selectedId && id !== selectedId && !neighbours.has(id),
            linked: !!selectedId && neighbours.has(id),
          },
          selected: id === selectedId,
          width: NODE_WIDTH,
          dragging: existing?.dragging,
        }
      })
    })
    // update.isPending intentionally omitted: it only guards against snapping back mid-save.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [services, positions, selectedId, neighbours, nodeNames, setNodes])

  return (
    <div className="h-full w-full" aria-label="Project canvas">
      <ReactFlow<ServiceNodeType>
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodeMouseEnter={(_e, n) => setHoveredId(n.id)}
        onNodeMouseLeave={() => setHoveredId(undefined)}
        onNodesChange={onNodesChange}
        onNodeClick={(_e, n) => onSelect(n.id)}
        onPaneClick={() => onSelect(undefined)}
        onNodeDragStop={(_e, _n, dragged) => {
          // Persist the dragged cards, and pin any auto-placed cards where they are shown so
          // the client-side layout does not reshuffle them once the stack is broken up.
          const draggedIds = new Set(dragged.map((n) => n.id))
          const current = nodes.map((n) => (draggedIds.has(n.id) ? (dragged.find((d) => d.id === n.id) ?? n) : n))
          for (const n of current) {
            const x = Math.round(n.position.x)
            const y = Math.round(n.position.y)
            const svc = n.data.item.service
            if (svc.canvasX === x && svc.canvasY === y) continue
            update.mutate({ id: n.id, canvasX: x, canvasY: y })
          }
        }}
        nodesConnectable={false}
        elementsSelectable
        selectNodesOnDrag={false}
        fitView
        fitViewOptions={{ maxZoom: 1, padding: 0.35 }}
        minZoom={0.25}
        maxZoom={1.75}
        deleteKeyCode={null}
      >
        <Background variant={BackgroundVariant.Dots} gap={20} size={1.4} color="var(--canvas-dot)" />
        <Controls showInteractive={false} position="bottom-left" />
        <FocusSelected selectedId={selectedId} />
      </ReactFlow>
      {services.length === 0 && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center p-6">
          <div className="pointer-events-auto flex max-w-sm flex-col items-center px-8 py-10 text-center animate-rise">
            <h2 className="text-[22px] font-semibold">This project is empty</h2>
            <p className="mt-2 text-[15px] leading-relaxed text-fg-muted">
              Add an app from GitHub or a container image, a database, or a bucket. It deploys as soon as you add it.
            </p>
            <Button variant="primary" className="mt-6" icon={<Plus className="size-4" />} onClick={onCreate}>
              Add to Project
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}

/**
 * Selecting a service brings it to the centre of the space left of the inspector, a little
 * closer, the way a photo comes forward when you pick it (experience.md, "Inspector").
 */
function FocusSelected({ selectedId }: { selectedId: string | undefined }) {
  const flow = useReactFlow<ServiceNodeType>()
  // On a fresh load the cards are measured (and fitted to view) only after the first render:
  // wait for that, or a selection from the URL would stay hidden under the inspector.
  const ready = useNodesInitialized()
  useEffect(() => {
    if (!selectedId || !ready) return
    // Wait a frame for the inspector to mount so its edge is known.
    const id = requestAnimationFrame(() => {
      const node = flow.getNode(selectedId)
      const pane = document.querySelector('.react-flow')
      if (!node || !pane) return
      const paneRect = pane.getBoundingClientRect()
      const inspector = document.querySelector('[data-inspector]')
      const visibleRight = inspector ? inspector.getBoundingClientRect().left : paneRect.right
      const visibleWidth = Math.max(visibleRight - paneRect.left, 320)
      const zoom = Math.min(Math.max(flow.getZoom(), 1), 1.15)
      // Centre of the visible part, expressed as an offset from the pane's centre.
      const offset = (paneRect.width - visibleWidth) / 2 / zoom
      const cx = node.position.x + NODE_WIDTH / 2 + offset
      const cy = node.position.y + (node.measured?.height ?? 140) / 2
      void flow.setCenter(cx, cy, { zoom, duration: 520, ease: easeOutQuint })
    })
    return () => cancelAnimationFrame(id)
  }, [selectedId, ready, flow])
  return null
}

const easeOutQuint = (t: number) => 1 - Math.pow(1 - t, 5)

/** Seconds since a moment, ticking once a second while `on`. */
function useElapsed(since: string | null | undefined, on: boolean): string {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!on) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [on])
  if (!since || !on) return ''
  const s = Math.max(0, Math.floor((now - new Date(since).getTime()) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

const ServiceNode = memo(function ServiceNode({ data, selected }: NodeProps<ServiceNodeType>) {
  const { item, nodeName, dimmed, linked } = data
  const { service, config, deployment, domains, volumes } = item
  const status = serviceStatusInfo(deployment)
  const domain = domains[0]
  const volume = volumes[0]
  const running = deployment?.status === 'active' && (item.replicas?.length ?? 0) > 0
  const failed = status.tone === 'danger'
  const busy = status.busy
  const pending = pendingChanges(item)
  const changed = pending.any
  const elapsed = useElapsed(deployment?.buildStartedAt ?? deployment?.createdAt, busy)
  return (
    <div
      role="button"
      aria-label={`${service.name}, ${status.label}${changed ? `, ${pending.label.toLowerCase()}` : ''}`}
      aria-pressed={selected}
      className={cn(
        'node-card relative flex flex-col rounded-[18px] bg-surface p-[18px] transition-[opacity,transform,box-shadow,filter] duration-300 ease-out',
        busy && 'node-busy',
        selected
          ? 'z-10 scale-[1.04] shadow-[0_0_0_2px_var(--accent),0_24px_60px_-18px_rgb(0_0_0/0.45)]'
          : failed
            ? 'shadow-[0_0_0_1.5px_color-mix(in_srgb,var(--danger)_70%,transparent),0_10px_30px_-14px_color-mix(in_srgb,var(--danger)_45%,transparent)]'
            : changed && !busy
              ? 'shadow-[0_0_0_1.5px_var(--change),0_12px_32px_-14px_color-mix(in_srgb,var(--change)_60%,transparent)]'
              : 'shadow-[0_1px_2px_rgb(0_0_0/0.06),0_8px_24px_-12px_rgb(0_0_0/0.18),0_0_0_0.5px_var(--border-strong)] hover:-translate-y-0.5 hover:shadow-[0_2px_4px_rgb(0_0_0/0.06),0_16px_36px_-14px_rgb(0_0_0/0.28),0_0_0_0.5px_var(--border-strong)]',
        dimmed && 'scale-[0.97] opacity-40 saturate-0',
        linked && 'shadow-[0_0_0_1px_color-mix(in_srgb,var(--fg)_35%,transparent),0_8px_24px_-12px_rgb(0_0_0/0.25)]',
      )}
      style={{ width: NODE_WIDTH }}
    >
      {/* Connections are drawn between the cards' sides (ConnectionEdge); React Flow only needs
          a handle of each kind to accept them. */}
      <Handle type="target" position={Position.Top} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <Handle type="source" position={Position.Bottom} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <div className="flex items-start gap-3">
        <ServiceIcon service={service} source={config.source} size="lg" />
        <div className="min-w-0 flex-1 pt-0.5">
          <p className="truncate text-[15px] leading-tight font-semibold">{service.name}</p>
          <p className="mt-1 truncate text-[12px] text-fg-subtle">{serviceKindLabel(service, config.source)}</p>
        </div>
        {volume && (
          <span
            className="inline-flex h-6 items-center gap-1 rounded-full bg-surface-2 px-2 text-[11px] text-fg-muted"
            title={`Volume at ${volume.mountPath}`}
          >
            <HardDrive className="size-3" />
            {volume.usedBytes > 0 ? bytes(volume.usedBytes, 0) : 'Volume'}
          </span>
        )}
      </div>

      {domain && (
        <p className="mt-4 flex min-w-0 items-center gap-1.5 text-[12.5px] text-fg-muted">
          <Globe className="size-3.5 shrink-0" />
          <span className="truncate">{domain.hostname}</span>
        </p>
      )}

      {changed && !busy && (
        <p
          className="mt-3 inline-flex w-fit items-center gap-1.5 rounded-full bg-change-soft px-2.5 py-1 text-[11.5px] font-semibold text-change"
          title="Saved, not deployed yet: the running deployment still uses the previous values."
        >
          <span className="relative inline-flex size-1.5" aria-hidden>
            <span className="absolute inset-0 rounded-full bg-change animate-pulse-dot" />
            <span className="relative size-1.5 rounded-full bg-change" />
          </span>
          {pending.label}
        </p>
      )}

      <div className="mt-4 flex items-center justify-between gap-2 border-t border-border pt-3 text-[12.5px]">
        <span className="flex min-w-0 items-center gap-2">
          <span className={cn('inline-flex shrink-0 items-center gap-1.5 font-medium', failed ? 'text-danger' : busy ? 'text-warning' : 'text-fg')}>
            <StatusDot info={status} className="size-2 [&>span]:size-2" />
            {status.label}
            {busy && elapsed && <span className="font-mono text-[11.5px] tabular-nums opacity-80">{elapsed}</span>}
          </span>
          {nodeName && !busy && (
            <span className="inline-flex min-w-0 items-center gap-1 text-fg-subtle" title={`Runs on ${nodeName}`}>
              <Server className="size-3 shrink-0" />
              <span className="truncate">{nodeName}</span>
            </span>
          )}
        </span>
        {running && (
          <span className="flex items-center gap-2.5 font-mono text-[11px] text-fg-muted tabular-nums">
            <span title="CPU">{percent(item.cpuPercent)}</span>
            <span title="Memory">{megabytes(item.memoryMB)}</span>
          </span>
        )}
      </div>
      {failed && deployment?.statusDetail && (
        <p className="mt-2 line-clamp-2 text-[12px] leading-snug text-danger/90">{deployment.statusDetail}</p>
      )}
    </div>
  )
})

const nodeTypes: NodeTypes = { service: ServiceNode as NodeTypes[string] }
const edgeTypes: EdgeTypes = { connection: ConnectionEdge as EdgeTypes[string] }
