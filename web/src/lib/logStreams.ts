// React hooks around the server-sent event log streams.
import { useEffect, useRef, useState } from 'react'
import { streamUrls } from './api'
import type { Deployment, DeploymentLogLine, RuntimeLogLine, UUID } from './types'

const MAX_LINES = 10_000

export type StreamState = 'connecting' | 'live' | 'ended' | 'reconnecting' | 'error'

// eslint-disable-next-line no-control-regex
const ANSI_RE = /\u001b\[[0-9;?]*[ -/]*[@-~]|\u001b\][^\u0007]*(\u0007|\u001b\\)|\u001b[@-Z\\-_]/g

/** Removes ANSI escape sequences and carriage returns so logs render as plain text. */
export function stripAnsi(s: string): string {
  return s.replace(ANSI_RE, '').replace(/\r/g, '')
}

function parse<T>(e: Event): T | null {
  if (!(e instanceof MessageEvent) || typeof e.data !== 'string') return null
  try {
    return JSON.parse(e.data) as T
  } catch {
    return null
  }
}

function cap<T>(lines: T[]): T[] {
  return lines.length > MAX_LINES ? lines.slice(lines.length - MAX_LINES) : lines
}

export interface DeploymentLogsResult {
  lines: DeploymentLogLine[]
  deployment: Deployment | null
  state: StreamState
}

interface Keyed<T> {
  key: string
  value: T
}

/** Streams build + deploy logs of one deployment until it reaches a final state. */
export function useDeploymentLogs(deploymentId: UUID | null): DeploymentLogsResult {
  const initial: DeploymentLogsResult = { lines: [], deployment: null, state: 'connecting' }
  const [data, setData] = useState<Keyed<DeploymentLogsResult>>({ key: '', value: initial })
  const key = deploymentId ?? ''

  useEffect(() => {
    if (!deploymentId) return
    // Updates for an older stream are ignored; the first update for this one starts fresh.
    const update = (fn: (v: DeploymentLogsResult) => DeploymentLogsResult) =>
      setData((prev) => ({ key: deploymentId, value: fn(prev.key === deploymentId ? prev.value : initial) }))
    let lastSeq = 0
    let ended = false
    const es = new EventSource(streamUrls.deploymentLogs(deploymentId), { withCredentials: true })
    es.onopen = () => update((v) => ({ ...v, state: 'live' }))
    es.addEventListener('logs', (e) => {
      const batch = parse<DeploymentLogLine[]>(e)
      if (!batch?.length) return
      // The stream restarts from the beginning after a reconnect; skip what we already have.
      const fresh = batch.filter((l) => l.seq > lastSeq).map((l) => ({ ...l, line: stripAnsi(l.line) }))
      if (!fresh.length) return
      lastSeq = fresh[fresh.length - 1].seq
      update((v) => ({ ...v, lines: cap(v.lines.concat(fresh)) }))
    })
    es.addEventListener('deployment', (e) => {
      const d = parse<Deployment>(e)
      if (d) update((v) => ({ ...v, deployment: d }))
    })
    es.addEventListener('end', () => {
      ended = true
      es.close()
      update((v) => ({ ...v, state: 'ended' }))
    })
    es.onerror = () => {
      if (ended) return
      const state: StreamState = es.readyState === EventSource.CLOSED ? 'error' : 'reconnecting'
      update((v) => ({ ...v, state }))
    }
    return () => es.close()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [deploymentId])

  return data.key === key ? data.value : initial
}

export interface RuntimeLogsResult {
  lines: RuntimeLogLine[]
  state: StreamState
  error: string | null
  retry: () => void
}

interface RuntimeData {
  lines: RuntimeLogLine[]
  state: StreamState
  error: string | null
}

const runtimeInitial: RuntimeData = { lines: [], state: 'connecting', error: null }

/**
 * Follows the runtime logs of a service's active deployment. `paused` buffers incoming
 * lines without rendering them; they are flushed when resumed.
 */
export function useRuntimeLogs(
  serviceId: UUID,
  environmentId: UUID,
  activeDeploymentId: UUID | null,
  paused: boolean,
): RuntimeLogsResult {
  const [attempt, setAttempt] = useState(0)
  const key = `${serviceId}:${environmentId}:${activeDeploymentId}:${attempt}`
  const [data, setData] = useState<Keyed<RuntimeData>>({ key: '', value: runtimeInitial })
  const pausedRef = useRef(paused)
  const buffer = useRef<RuntimeLogLine[]>([])

  useEffect(() => {
    pausedRef.current = paused
    if (paused || !buffer.current.length) return
    const pending = buffer.current
    buffer.current = []
    setData((prev) => ({ ...prev, value: { ...prev.value, lines: cap(prev.value.lines.concat(pending)) } }))
  }, [paused])

  useEffect(() => {
    if (!activeDeploymentId) return
    buffer.current = []
    const update = (fn: (v: RuntimeData) => RuntimeData) =>
      setData((prev) => ({ key, value: fn(prev.key === key ? prev.value : runtimeInitial) }))
    let opens = 0
    let closedByServer = false
    const es = new EventSource(streamUrls.runtimeLogs(serviceId, environmentId), { withCredentials: true })
    es.onopen = () => {
      // The server replays the tail on every connection; start over to avoid duplicates.
      const reset = opens++ > 0
      if (reset) buffer.current = []
      update((v) => ({ ...v, lines: reset ? [] : v.lines, state: 'live', error: null }))
    }
    es.addEventListener('logs', (e) => {
      const batch = parse<RuntimeLogLine[]>(e)
      if (!batch?.length) return
      const clean = batch.map((l) => ({ ...l, line: stripAnsi(l.line) }))
      if (pausedRef.current) {
        buffer.current = cap(buffer.current.concat(clean))
      } else {
        update((v) => ({ ...v, lines: cap(v.lines.concat(clean)) }))
      }
    })
    es.addEventListener('error', (e) => {
      // Either the server's own "error" event (with data) or a transport error.
      const payload = parse<{ error?: string }>(e)
      if (payload?.error) {
        closedByServer = true
        es.close()
        const message = payload.error
        update((v) => ({ ...v, state: 'error', error: message }))
        return
      }
      if (closedByServer) return
      if (es.readyState === EventSource.CLOSED) {
        const message = opens === 0 ? 'Could not open the log stream. Is the service running?' : 'The log stream closed.'
        update((v) => ({ ...v, state: 'error', error: message }))
      } else {
        update((v) => ({ ...v, state: 'reconnecting' }))
      }
    })
    return () => es.close()
  }, [serviceId, environmentId, activeDeploymentId, key])

  const retry = () => setAttempt((n) => n + 1)
  if (!activeDeploymentId) {
    return { lines: [], state: 'error', error: 'The service has no running deployment.', retry }
  }
  return { ...(data.key === key ? data.value : runtimeInitial), retry }
}
