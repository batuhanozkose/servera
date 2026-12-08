import { Link } from '@tanstack/react-router'
import { ArrowUpRight, Pause, Play, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { useRuntimeLogs } from '@/lib/logStreams'
import { LogViewer } from './LogViewer'
import type { ServicePanelContext } from './ServicePanel'

/**
 * The service's runtime output, from the log store (ADR 0020): its recent history, earlier
 * deployments included, then new lines as they are written. The full search is in Logs.
 */
export function LogsTab({ ctx }: { ctx: ServicePanelContext }) {
  const { service, deployment } = ctx.node
  const [paused, setPaused] = useState(false)
  const [clearedAt, setClearedAt] = useState<number>(0)
  // The stream starts over when a new deployment comes up, so its first lines show at once.
  const streamKey = deployment?.id ?? 'none'
  const { lines, state, error, retry } = useRuntimeLogs(service.id, ctx.environment.id, streamKey, paused)
  const serviceQuery = `@service:${/\s/.test(service.name) ? `"${service.name}"` : service.name}`
  const visible = clearedAt ? lines.filter((l) => new Date(l.ts).getTime() > clearedAt) : lines
  const multiReplica = (ctx.node.replicas?.length ?? 0) > 1

  return (
    <div className="flex h-full flex-col px-7 pt-5 pb-6">
      <LogViewer
        lines={visible.map((l, i) => ({
          key: `${l.ts}:${i}`,
          ts: l.ts,
          // Colour by what the line says, not where it was written (Postgres logs to stderr).
          stream: l.level === 'error' ? 'stderr' : l.stream === 'stderr' ? 'stdout' : l.stream,
          text: l.line,
          source: multiReplica ? l.source?.replace(/^srv-[^-]+-[0-9a-f]+-/, '#') : undefined,
        }))}
        emptyText={
          state === 'error'
            ? error ?? 'The log stream is unavailable.'
            : state === 'live'
              ? 'No output yet. New lines appear here as the service writes them.'
              : 'Connecting…'
        }
        toolbar={
          <>
            <Button
              size="md"
              icon={paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
              onClick={() => setPaused((p) => !p)}
              aria-pressed={paused}
              disabled={state === 'error'}
            >
              {paused ? 'Resume' : 'Pause'}
            </Button>
            <IconButton label="Clear view" onClick={() => setClearedAt(Date.now())}>
              <Trash2 className="size-4" />
            </IconButton>
            <Link
              to="/projects/$projectId/logs"
              params={{ projectId: ctx.projectId }}
              search={{ env: ctx.environment.id, q: serviceQuery }}
              className="inline-flex h-9 items-center gap-1.5 rounded-[11px] px-3 text-[13px] font-medium shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2"
            >
              Open in Logs <ArrowUpRight className="size-3.5" />
            </Link>
          </>
        }
        status={
          <>
            <span className="flex items-center gap-2">
              {state === 'live' && !paused && (
                <>
                  <span className="size-1.5 rounded-full bg-success animate-pulse-dot" aria-hidden /> Live
                </>
              )}
              {state === 'live' && paused && 'Paused, new lines are buffered'}
              {state === 'connecting' && 'Connecting…'}
              {state === 'reconnecting' && 'Reconnecting…'}
              {state === 'error' && (
                <>
                  <span className="text-danger">{error}</span>
                  <Button size="xs" variant="ghost" icon={<RefreshCw className="size-3" />} onClick={retry}>
                    Retry
                  </Button>
                </>
              )}
            </span>
            <span>Errors are shown in red · kept 7 days, across deploys</span>
          </>
        }
      />
    </div>
  )
}
