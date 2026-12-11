import {
  Background,
  BackgroundVariant,
  Handle,
  Position,
  ReactFlow,
  useReactFlow,
  type Node,
  type NodeProps,
  type NodeTypes,
  type EdgeTypes,
} from '@xyflow/react'
import { EthernetPort, Globe, HardDrive, Lock, Wrench } from 'lucide-react'
import { memo, useEffect, useMemo } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { AttentionMark } from '@/features/service/Attention'
import { ConnectionEdge, type ConnectionEdgeType, type ConnectionState } from '@/features/project/ConnectionEdge'
import { NODE_WIDTH } from '@/features/project/canvasLayout'
import { cn } from '@/lib/cn'
import type { ComposePreview, ComposeService, SourceConfig } from '@/lib/types'
import { becomes } from './composeText'

type PreviewNodeData = { service: ComposeService; dimmed: boolean; linked: boolean }
type PreviewNodeType = Node<PreviewNodeData, 'planned'>

const PUBLIC = {
  domain: { icon: Globe, label: 'Domain' },
  tcp: { icon: EthernetPort, label: 'TCP proxy' },
  '': { icon: Lock, label: 'Private' },
} as const

const PlannedNode = memo(function PlannedNode({ data, selected }: NodeProps<PreviewNodeType>) {
  const { service: s, dimmed, linked } = data
  const pub = s.build ? { icon: Wrench, label: 'Needs its repository' } : PUBLIC[s.public]
  const volume = s.volumes?.[0]
  const notes = s.notCarried?.length ?? 0
  return (
    <div
      role="button"
      aria-label={`${s.name}: ${becomes(s)}, ${pub.label}${notes ? `, ${notes} not carried over` : ''}`}
      aria-pressed={selected}
      className={cn(
        'group/node relative rounded-[16px] transition-[opacity,transform,filter,box-shadow] duration-200 ease-out',
        'hover:shadow-[0_0_0_8px_color-mix(in_srgb,var(--fg)_13%,transparent)]',
        selected && 'z-10 scale-[1.03]',
        dimmed && 'scale-[0.97] opacity-40 saturate-0',
      )}
      style={{ width: NODE_WIDTH }}
    >
      <Handle type="target" position={Position.Top} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <Handle type="source" position={Position.Bottom} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <div
        className={cn(
          'node-card relative z-[1] rounded-[16px] border border-border-strong bg-surface px-5 pt-5 pb-[18px] transition-[border-color,box-shadow] duration-300',
          selected
            ? 'shadow-[0_0_0_1.5px_var(--accent),0_24px_60px_-18px_rgb(0_0_0/0.5)]'
            : linked
              ? 'shadow-[0_0_0_1px_color-mix(in_srgb,var(--fg)_30%,transparent),0_12px_30px_-14px_rgb(0_0_0/0.35)]'
              : 'shadow-[0_10px_30px_-16px_rgb(0_0_0/0.35)] group-hover/node:border-[color-mix(in_srgb,var(--fg)_22%,transparent)]',
        )}
      >
        <div className="flex items-start gap-3.5">
          <ServiceIcon
            service={{ kind: s.managed ? 'database' : 'app', template: s.managed ? (s.database ?? '') : '', icon: s.managed ? (s.database ?? '') : '' }}
            source={(s.image ? { type: 'image', image: s.image } : { type: s.build ? 'repo' : '' }) as SourceConfig}
            className="mt-0.5 size-7 bg-transparent [&_img]:size-[28px] [&_svg]:size-[22px]"
          />
          <div className="min-w-0 flex-1">
            <p className="truncate text-[16px] leading-tight font-semibold">{s.name}</p>
            <p className="mt-1 truncate text-[13px] text-fg-muted">{becomes(s)}</p>
          </div>
        </div>
        <p className={cn('mt-7 flex items-center gap-2.5 text-[13.5px] font-medium', s.build ? 'text-warning' : 'text-fg-muted')}>
          <pub.icon className="size-[18px]" aria-hidden />
          {pub.label}
          {s.public === 'domain' && s.port ? <span className="font-mono text-[12px] opacity-80">:{s.port}</span> : null}
          <span className="ml-auto" title={s.notCarried?.map((n) => n.what).join('\n')}>
            <AttentionMark count={notes} />
          </span>
        </p>
      </div>
      {volume && (
        <div
          className="-mt-4 flex w-full items-center gap-2.5 rounded-b-[16px] border border-t-0 border-border-strong bg-[color-mix(in_srgb,var(--fg)_3%,var(--bg))] px-5 pt-[26px] pb-3 text-[13px] text-fg-muted"
          title={s.volumes?.map((v) => v.path).join('\n')}
        >
          <HardDrive className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 flex-1 truncate font-mono text-[12px]">{volume.path}</span>
          {(s.volumes?.length ?? 0) > 1 && <span className="text-[12px]">+{(s.volumes?.length ?? 1) - 1}</span>}
        </div>
      )}
    </div>
  )
})

const nodeTypes: NodeTypes = { planned: PlannedNode as NodeTypes[string] }
const edgeTypes: EdgeTypes = { connection: ConnectionEdge as EdgeTypes[string] }

/** The variables of user that name target: the connection's label. */
function connectionKeys(user: ComposeService, target: ComposeService): string[] {
  return Object.entries(user.variables)
    .filter(([, v]) => v.includes(target.slug) || v.includes(target.name))
    .map(([k]) => k)
}

/**
 * Fits the view when the set of services changes or the inspector opens or closes (the canvas
 * narrows), not on every keystroke; a selected card comes to the middle of what is left.
 */
function FitOnChange({ signature, selected }: { signature: string; selected?: string }) {
  const rf = useReactFlow()
  const open = !!selected
  useEffect(() => {
    const t = setTimeout(() => {
      if (selected) void rf.fitView({ nodes: [{ id: selected }], maxZoom: 1, minZoom: 0.6, padding: 0.6, duration: 300 })
      else void rf.fitView({ maxZoom: 1, padding: 0.3, duration: 300 })
    }, 220) // after the canvas has narrowed or widened
    return () => clearTimeout(t)
    // selected's identity matters only through open, and a different card chosen while open
    // keeps the view: the person is comparing cards.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [signature, open, rf])
  return null
}

/** The plan drawn as the canvas will look: the same cards, connections and layout. */
export function ComposePreviewCanvas({
  preview,
  selected,
  onSelect,
}: {
  preview: ComposePreview
  selected?: string
  onSelect: (name: string | undefined) => void
}) {
  const services = preview.plan.services
  const neighbours = useMemo(() => {
    const out = new Set<string>()
    const sel = services.find((s) => s.name === selected)
    if (!sel) return out
    for (const u of sel.uses ?? []) out.add(u)
    for (const s of services) if (s.uses?.includes(sel.name)) out.add(s.name)
    return out
  }, [services, selected])
  const nodes = useMemo<PreviewNodeType[]>(
    () =>
      services.map((s) => {
        const [x, y] = preview.positions[s.name] ?? [0, 0]
        return {
          id: s.name,
          type: 'planned' as const,
          position: { x, y },
          data: { service: s, dimmed: !!selected && s.name !== selected && !neighbours.has(s.name), linked: neighbours.has(s.name) },
          selected: s.name === selected,
          draggable: false,
          width: NODE_WIDTH,
        }
      }),
    [services, preview.positions, selected, neighbours],
  )
  const edges = useMemo<ConnectionEdgeType[]>(
    () =>
      services.flatMap((s) =>
        (s.uses ?? [])
          .map((u) => services.find((t) => t.name === u))
          .filter((t): t is ComposeService => !!t)
          .map((t) => {
            const touches = !!selected && (s.name === selected || t.name === selected)
            const state: ConnectionState = touches ? 'active' : selected ? 'faded' : 'idle'
            return {
              id: `${s.name}->${t.name}`,
              type: 'connection' as const,
              source: s.name,
              target: t.name,
              selectable: false,
              focusable: false,
              zIndex: touches ? 1 : 0,
              ariaLabel: `${s.name} uses ${t.name}`,
              data: { keys: connectionKeys(s, t), state },
            }
          }),
      ),
    [services, selected],
  )
  const signature = services.map((s) => s.name).join(',')
  return (
    <ReactFlow<PreviewNodeType>
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      onNodeClick={(_e, n) => onSelect(n.id === selected ? undefined : n.id)}
      onPaneClick={() => onSelect(undefined)}
      nodesConnectable={false}
      nodesDraggable={false}
      elementsSelectable
      fitView
      fitViewOptions={{ maxZoom: 1, padding: 0.3 }}
      minZoom={0.25}
      maxZoom={1.5}
      deleteKeyCode={null}
      proOptions={{ hideAttribution: true }}
    >
      <Background variant={BackgroundVariant.Dots} gap={20} size={1.4} color="var(--canvas-dot)" />
      <FitOnChange signature={signature} selected={selected} />
    </ReactFlow>
  )
}
