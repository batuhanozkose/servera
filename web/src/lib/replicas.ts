// Where a deployment's replicas run (ADR 0031): replicas of a service without a volume can be spread
// across servers. A replica's container is named srv-<slug>-<deployment>-<index>.
import type { ClusterNode, Deployment, WorkloadStatus } from './types'

/** The replica index in a workload's name, or -1. */
export function replicaIndex(name: string): number {
  const n = Number(name.slice(name.lastIndexOf('-') + 1))
  return Number.isInteger(n) ? n : -1
}

/** The node replica i runs on. */
export function replicaNodeId(d: Deployment | null | undefined, i: number): string | null {
  if (!d) return null
  return d.replicaNodes?.[i] ?? d.nodeId
}

/** Replicas in index order, each with the name of its server. */
export function replicasWithNodes(d: Deployment | null | undefined, replicas: WorkloadStatus[], nodes: ClusterNode[] | undefined) {
  return [...replicas]
    .map((r) => {
      const i = replicaIndex(r.name)
      const id = replicaNodeId(d, i)
      return { ...r, index: i, node: nodes?.find((n) => n.id === id)?.name ?? null }
    })
    .sort((a, b) => a.index - b.index)
}

/** The names of the servers a deployment runs on, its own first. */
export function deploymentNodeNames(d: Deployment | null | undefined, nodes: ClusterNode[] | undefined): string[] {
  if (!d) return []
  const ids = [d.nodeId, ...(d.replicaNodes ?? [])].filter((x, i, all): x is string => !!x && all.indexOf(x) === i)
  return ids.map((id) => nodes?.find((n) => n.id === id)?.name).filter((x): x is string => !!x)
}
