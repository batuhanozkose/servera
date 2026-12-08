import { Pause, Play, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { useRuntimeLogs } from '@/lib/logStreams'
import { LogViewer } from './LogViewer'
import type { ServicePanelContext } from './ServicePanel'

export function LogsTab({ ctx }: { ctx: ServicePanelContext }) {
  const { service, deployment } = ctx.node
  const [paused, setPaused] = useState(false)
  const [clearedAt, setClearedAt] = useState<number>(0)
  const activeId = deployment && (deployment.status === 'active' || deployment.status === 'crashed') ? deployment.id : null
  const { lines, state, error, retry } = useRuntimeLogs(service.id, ctx.environment.id, activeId, paused)
  const visible = clearedAt ? lines.filter((l) => new Date(l.ts).getTime() > clearedAt) : lines
  const multiReplica = (ctx.node.replicas?.length ?? 0) > 1

  return (
    <div className="flex h-full flex-col px-7 pt-5 pb-6">
      <LogViewer
        lines={visible.map((l, i) => ({
          key: `${l.ts}:${i}`,
          ts: l.ts,
          stream: l.stream,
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
                  {activeId && (
                    <Button size="xs" variant="ghost" icon={<RefreshCw className="size-3" />} onClick={retry}>
                      Retry
                    </Button>
                  )}
                </>
              )}
            </span>
            <span>stderr lines are shown in red</span>
          </>
        }
      />
    </div>
  )
}
