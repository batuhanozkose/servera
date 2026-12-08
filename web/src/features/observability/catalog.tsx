import {
  Activity,
  ArrowDownToLine,
  ArrowUpFromLine,
  Cpu,
  Gauge,
  Globe,
  HardDrive,
  LayoutGrid,
  MemoryStick,
  ScrollText,
  TrendingUp,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { bytes } from '@/lib/format'
import type { BlockKind, DashboardBlock, ObsMetric } from '@/lib/types'

/** A series colour by its fixed slot (index.css, --series-1…8): colour follows the item. */
export const seriesColor = (slot: number) => `var(--series-${(slot % 8) + 1})`

/** What a block can be, in the order the Add Block menu lists them. */
export const BLOCK_KINDS: Array<{ kind: BlockKind; label: string; icon: ReactNode; description: string; group: string }> = [
  { kind: 'usage', label: 'Resource Usage', icon: <LayoutGrid />, description: 'What the environment uses now, and moved in the range', group: 'Overview' },
  { kind: 'cpu', label: 'CPU Usage', icon: <Cpu />, description: 'vCPU in use by each service', group: 'Resources' },
  { kind: 'memory', label: 'Memory Usage', icon: <MemoryStick />, description: 'Memory in use by each service', group: 'Resources' },
  { kind: 'egress', label: 'Network Egress', icon: <ArrowUpFromLine />, description: 'Bytes each service sent', group: 'Resources' },
  { kind: 'ingress', label: 'Network Ingress', icon: <ArrowDownToLine />, description: 'Bytes each service received', group: 'Resources' },
  { kind: 'disk', label: 'Disk Usage', icon: <HardDrive />, description: 'Space used on each volume', group: 'Resources' },
  { kind: 'requests', label: 'HTTP Requests', icon: <Activity />, description: 'Requests through the edge, per service', group: 'HTTP' },
  { kind: 'errors', label: 'HTTP 5xx Rate', icon: <TrendingUp />, description: 'Share of responses that were server errors', group: 'HTTP' },
  { kind: 'latency', label: 'HTTP Latency', icon: <Gauge />, description: '95th percentile response time', group: 'HTTP' },
  { kind: 'http_logs', label: 'HTTP Logs', icon: <Globe />, description: 'Recent requests, filtered by status', group: 'Logs' },
  { kind: 'logs', label: 'Logs', icon: <ScrollText />, description: 'Recent output of the services, filtered', group: 'Logs' },
]

export const kindInfo = (k: BlockKind) => BLOCK_KINDS.find((b) => b.kind === k) ?? BLOCK_KINDS[0]

/** The time ranges a dashboard shows; HTTP data reaches back 24 hours, resources 7 days. */
export const RANGES = [
  { id: '15m', label: 'Last 15 min' },
  { id: '1h', label: 'Last hour' },
  { id: '6h', label: 'Last 6 hours' },
  { id: '24h', label: 'Last 24 hours' },
  { id: '168h', label: 'Last 7 days' },
] as const
export type RangeId = (typeof RANGES)[number]['id']

export const formats: Record<ObsMetric, (v: number) => string> = {
  cpu: (v) => `${v < 0.1 && v > 0 ? v.toFixed(2) : v.toFixed(1)} vCPU`,
  memory: (v) => bytes(v, v >= 1 << 30 ? 2 : 0),
  egress: (v) => bytes(v, 0),
  ingress: (v) => bytes(v, 0),
  disk: (v) => bytes(v, v >= 1 << 30 ? 2 : 0),
  requests: (v) => (v >= 1000 ? `${(v / 1000).toFixed(1)}k` : `${Math.round(v)}`),
  errors: (v) => `${v.toFixed(v < 10 ? 1 : 0)}%`,
  latency: (v) => (v >= 1000 ? `${(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`),
}

export interface BlockContext {
  projectId: string
  envId: string
  range: RangeId
  live: boolean
  /** A stable colour slot per service (and per volume, by its service), by project order. */
  slotOf: (id: string) => number
}

export const refetch = (live: boolean) => (live ? 15_000 : false)

let seq = 0
export const newBlockId = () => `b${Date.now().toString(36)}${(seq++).toString(36)}`

/** The dashboard a new environment starts with when asked for a simple one. */
export function simpleDashboard(): DashboardBlock[] {
  const b = (kind: BlockKind, extra: Partial<DashboardBlock> = {}): DashboardBlock => ({
    id: newBlockId(),
    kind,
    title: kindInfo(kind).label,
    ...extra,
  })
  return [
    b('usage'),
    b('logs', { title: 'Error Logs', errorsOnly: true }),
    b('cpu'),
    b('memory'),
    b('egress'),
    b('disk'),
    b('requests'),
    b('latency'),
  ]
}
