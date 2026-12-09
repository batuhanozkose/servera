// Live changes: what an AI agent, the CLI, a teammate or a finishing deploy changes appears while
// the dashboard is open. The server streams which project and resource changed (ids, never content);
// the queries that touch them are refreshed, in one batch when several arrive together.
import { useQueryClient, type Query } from '@tanstack/react-query'
import { useEffect } from 'react'
import { streamUrls } from './api'

interface LiveChange {
  project?: string
  kind: string
  action: string
  target?: string
}

/** Kinds whose queries are not scoped to a project. */
const installationKeys: Record<string, string[]> = {
  node: ['nodes'],
  settings: ['settings', 'setup'],
  system: ['system'],
  notification_channel: ['settings'],
}

export function useLiveChanges() {
  const qc = useQueryClient()
  useEffect(() => {
    let es: EventSource | null = null
    let retry: ReturnType<typeof setTimeout> | undefined
    let flush: ReturnType<typeof setTimeout> | undefined
    let pending: LiveChange[] = []
    let closed = false

    const refresh = () => {
      const batch = pending
      pending = []
      const ids = new Set<string>()
      const roots = new Set<string>(['projects'])
      for (const c of batch) {
        if (c.project) ids.add(c.project)
        if (c.target) ids.add(c.target)
        for (const k of installationKeys[c.kind] ?? []) roots.add(k)
        if (c.project) {
          // The open service panel's queries (domains, variables, deployments…) are keyed by the
          // service, which a domain's or a variable's event does not name; only open ones refetch.
          roots.add('service')
          roots.add('shared-variables')
        }
      }
      void qc.invalidateQueries({
        predicate: (q: Query) => {
          const key = q.queryKey as unknown[]
          return roots.has(String(key[0])) || key.some((part) => typeof part === 'string' && ids.has(part))
        },
      })
    }

    const connect = () => {
      if (closed) return
      es = new EventSource(streamUrls.changes(), { withCredentials: true })
      es.addEventListener('change', (e) => {
        try {
          pending.push(JSON.parse((e as MessageEvent<string>).data) as LiveChange)
        } catch {
          return
        }
        clearTimeout(flush)
        flush = setTimeout(refresh, 250)
      })
      es.onerror = () => {
        // The browser reconnects on its own unless the server refused the stream (signed out, an
        // older server without it): then try again later, quietly.
        if (es?.readyState === EventSource.CLOSED) {
          es.close()
          retry = setTimeout(connect, 15_000)
        }
      }
    }
    connect()
    return () => {
      closed = true
      clearTimeout(retry)
      clearTimeout(flush)
      es?.close()
    }
  }, [qc])
}
