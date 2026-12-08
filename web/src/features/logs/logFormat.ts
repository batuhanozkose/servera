import type { LogLevel, LogRecord } from '@/lib/types'

/** Quick ranges, newest first in what they cover. Data reaches back as far as retention (7 days by default). */
export const QUICK_RANGES = [
  { id: '5m', label: '5 min' },
  { id: '15m', label: '15 min' },
  { id: '30m', label: '30 min' },
  { id: '1h', label: '1 hour' },
  { id: '3h', label: '3 hours' },
  { id: '6h', label: '6 hours' },
  { id: '24h', label: '1 day' },
  { id: '168h', label: '7 days' },
  { id: '720h', label: '30 days' },
] as const

export const isRelative = (from: string) => /^\d+[mh]$/.test(from)

/** Level → the colour of its marker: red errors, amber warnings, blue info, grey debug. */
export const levelColor: Record<LogLevel, string> = {
  error: 'var(--danger)',
  warn: 'var(--warning)',
  info: 'var(--series-1)',
  debug: 'var(--fg-subtle)',
}

export const levelLabel: Record<LogLevel, string> = { error: 'Error', warn: 'Warning', info: 'Info', debug: 'Debug' }

/** "GMT+1" for the browser's zone. */
export function zoneLabel(d = new Date()) {
  const off = -d.getTimezoneOffset()
  const h = Math.trunc(off / 60)
  const m = Math.abs(off % 60)
  return `GMT${off >= 0 ? '+' : '-'}${Math.abs(h)}${m ? `:${String(m).padStart(2, '0')}` : ''}`
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0')

/** 2026-12-08 09:41:24, in local time. */
export function stamp(iso: string, ms = false) {
  const d = new Date(iso)
  const s = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
  return ms ? `${s}.${pad(d.getMilliseconds(), 3)}` : s
}

/** A value for a datetime-local input. */
export function toLocalInput(d: Date) {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function asJSON(l: LogRecord, meta?: { projectId: string; environmentId: string }) {
  return {
    timestamp: l.ts,
    message: l.message,
    severity: l.level,
    attributes: l.attributes ?? {},
    tags: {
      ...(meta ? { project: meta.projectId, environment: meta.environmentId } : {}),
      service: l.serviceId,
      serviceName: l.service,
      deployment: l.deploymentId,
      replica: l.replica,
      stream: l.stream,
    },
  }
}

const csvCell = (v: unknown) => {
  const s = v == null ? '' : typeof v === 'string' ? v : JSON.stringify(v)
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

/** Logs as plain text, JSON (one object per line) or CSV. */
export function exportLogs(lines: LogRecord[], format: 'text' | 'json' | 'csv') {
  if (format === 'json') return lines.map((l) => JSON.stringify(asJSON(l))).join('\n')
  if (format === 'csv') {
    const head = 'timestamp,service,level,message,attributes,deployment,replica'
    return [head, ...lines.map((l) => [l.ts, l.service, l.level, l.message, l.attributes ?? '', l.deploymentId ?? '', l.replica].map(csvCell).join(','))].join('\n')
  }
  return lines.map((l) => `${l.ts} ${l.service} [${l.level}] ${l.message}${l.attributes ? ' ' + JSON.stringify(l.attributes) : ''}`).join('\n')
}

export function download(name: string, text: string, type: string) {
  const url = URL.createObjectURL(new Blob([text], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** 15m, 3h → milliseconds. */
export function parseDuration(v: string) {
  const n = Number(v.slice(0, -1))
  return v.endsWith('h') ? n * 3600_000 : n * 60_000
}
