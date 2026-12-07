import { useEffect, useRef, useState } from 'react'
import type { CanvasService } from '@/lib/types'

export interface Sample {
  t: number
  cpu: number
  memMB: number
}

export type MetricsHistory = Record<string, Sample[]>

const MAX_SAMPLES = 120 // 6 minutes at the 3 s canvas poll interval

/**
 * Accumulates per-replica CPU and memory samples from the canvas poll while the service
 * panel is open. History lives only in memory.
 */
export function useMetricsHistory(node: CanvasService): MetricsHistory {
  const [history, setHistory] = useState<MetricsHistory>({})
  const lastUpdate = useRef<string>('')

  useEffect(() => {
    const replicas = node.replicas ?? []
    const stamp = replicas.map((r) => `${r.name}:${r.cpuPercent}:${r.memoryBytes}`).join('|')
    if (!replicas.length || stamp === lastUpdate.current) return
    lastUpdate.current = stamp
    const t = Date.now()
    setHistory((prev) => {
      const next: MetricsHistory = {}
      for (const r of replicas) {
        const series = prev[r.name] ?? []
        const s = { t, cpu: r.cpuPercent, memMB: r.memoryBytes / (1 << 20) }
        next[r.name] = series.length >= MAX_SAMPLES ? [...series.slice(1), s] : [...series, s]
      }
      return next
    })
  }, [node.replicas])

  return history
}
