import {
  Background,
  BackgroundVariant,
  Controls,
  ReactFlow,
  useNodesState,
  useReactFlow,
  type Node,
  type NodeProps,
  type NodeTypes,
} from '@xyflow/react'
import { Globe, HardDrive, Plus, Server } from 'lucide-react'
import { memo, useEffect, useMemo } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { serviceKindLabel } from '@/lib/serviceKind'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { cn } from '@/lib/cn'
import { bytes, megabytes, percent } from '@/lib/format'
import { useNodes, useUpdateService } from '@/lib/queries'
import { serviceStatusInfo, toneText } from '@/lib/status'
import type { CanvasService } from '@/lib/types'
import { layoutPositions, NODE_WIDTH } from './canvasLayout'

/** nodeName is set only when the installation has more than one node. */
type ServiceNodeData = { item: CanvasService; nodeName?: string }
type ServiceNodeType = Node<ServiceNodeData, 'service'>

export function ProjectCanvas({
  projectId,
  services,
  selectedId,
  onSelect,
  onCreate,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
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
          data: { item, nodeName: item.deployment?.nodeId ? nodeNames?.get(item.deployment.nodeId) : undefined },
          selected: id === selectedId,
          width: NODE_WIDTH,
          dragging: existing?.dragging,
        }
      })
    })
    // update.isPending intentionally omitted: it only guards against snapping back mid-save.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [services, positions, selectedId, nodeNames, setNodes])

  return (
    <div className="h-full w-full" aria-label="Project canvas">
      <ReactFlow<ServiceNodeType>
        nodes={nodes}
        edges={[]}
        nodeTypes={nodeTypes}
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
        fitViewOptions={{ maxZoom: 1, padding: 0.3 }}
        minZoom={0.25}
        maxZoom={1.75}
        deleteKeyCode={null}
      >
        <Background variant={BackgroundVariant.Dots} gap={20} size={1.4} color="var(--canvas-dot)" />
        <Controls showInteractive={false} position="bottom-left" />
        <KeepSelectedVisible selectedId={selectedId} />
      </ReactFlow>
      {services.length === 0 && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center p-6">
          <div className="pointer-events-auto flex max-w-sm flex-col items-center rounded-xl border border-dashed border-border-strong bg-surface/80 px-8 py-10 text-center backdrop-blur">
            <h2 className="text-[15px] font-medium">Add your first service</h2>
            <p className="mt-1.5 text-[13px] text-fg-muted">
              Deploy a GitHub repository, a Docker image, or a database from a template.
            </p>
            <Button variant="primary" className="mt-5" icon={<Plus className="size-4" />} onClick={onCreate}>
              Create a service
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}

/**
 * When a service is selected (for example from the command palette) and its card sits
 * under the side panel, pan so the card is visible to the left of the panel.
 */
function KeepSelectedVisible({ selectedId }: { selectedId: string | undefined }) {
  const flow = useReactFlow<ServiceNodeType>()
  useEffect(() => {
    if (!selectedId) return
    const id = requestAnimationFrame(() => {
      const node = flow.getNode(selectedId)
      const panel = document.querySelector('aside[aria-label$=" service"]')
      const pane = document.querySelector('.react-flow')
      if (!node || !panel || !pane) return
      const paneRect = pane.getBoundingClientRect()
      const visibleRight = panel.getBoundingClientRect().left
      const zoom = flow.getZoom()
      const left = flow.flowToScreenPosition(node.position)
      const right = left.x + NODE_WIDTH * zoom
      if (right <= visibleRight - 16 && left.x >= paneRect.left) return
      const visibleWidth = visibleRight - paneRect.left
      const cx = node.position.x + NODE_WIDTH / 2 + (paneRect.width - visibleWidth) / 2 / zoom
      const cy = node.position.y + (node.measured?.height ?? 120) / 2
      void flow.setCenter(cx, cy, { zoom, duration: 300 })
    })
    return () => cancelAnimationFrame(id)
  }, [selectedId, flow])
  return null
}

const ServiceNode = memo(function ServiceNode({ data, selected }: NodeProps<ServiceNodeType>) {
  const { item, nodeName } = data
  const { service, config, deployment, domains, volumes } = item
  const status = serviceStatusInfo(deployment)
  const domain = domains[0]
  const volume = volumes[0]
  const running = deployment?.status === 'active' && (item.replicas?.length ?? 0) > 0
  return (
    <div
      role="button"
      aria-label={`${service.name}, ${status.label}`}
      aria-pressed={selected}
      className={cn(
        'flex flex-col gap-3 rounded-[var(--radius-card)] border bg-surface p-3.5 shadow-card transition-[border-color,box-shadow]',
        selected ? 'border-accent ring-2 ring-accent/30' : 'border-border hover:border-border-strong',
      )}
      style={{ width: NODE_WIDTH }}
    >
      <div className="flex items-center gap-2.5">
        <ServiceIcon service={service} source={config.source} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-semibold leading-tight">{service.name}</p>
          <p className="truncate text-[11px] text-fg-subtle">{serviceKindLabel(service, config.source)}</p>
        </div>
        {volume && (
          <span
            className="inline-flex h-5 items-center gap-1 rounded-md border border-border px-1.5 text-[10px] text-fg-muted"
            title={`Volume at ${volume.mountPath}`}
          >
            <HardDrive className="size-3" />
            {volume.usedBytes > 0 ? bytes(volume.usedBytes, 0) : 'Volume'}
          </span>
        )}
      </div>
      {domain ? (
        <p className="flex min-w-0 items-center gap-1.5 text-[12px] text-fg-muted">
          <Globe className="size-3 shrink-0" />
          <span className="truncate">{domain.hostname}</span>
        </p>
      ) : null}
      <div className="flex items-center justify-between gap-2 border-t border-border pt-2.5 text-[11px]">
        <span className="flex min-w-0 items-center gap-2">
          <span className={cn('inline-flex shrink-0 items-center gap-1.5 font-medium', toneText[status.tone])}>
            <StatusDot info={status} />
            {status.label}
          </span>
          {nodeName && (
            <span className="inline-flex min-w-0 items-center gap-1 text-fg-subtle" title={`Runs on ${nodeName}`}>
              <Server className="size-3 shrink-0" />
              <span className="truncate">{nodeName}</span>
            </span>
          )}
        </span>
        {running && (
          <span className="flex items-center gap-2 font-mono text-[10.5px] text-fg-muted tabular-nums">
            <span title="CPU">{percent(item.cpuPercent)}</span>
            <span title="Memory">{megabytes(item.memoryMB)}</span>
          </span>
        )}
      </div>
    </div>
  )
})

const nodeTypes: NodeTypes = { service: ServiceNode as NodeTypes[string] }
