import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import type { ServicePanelContext } from './ServicePanel'

/** Restore drills: the latest backup restored into a throwaway database and verified. */
export function DrillsCard({ ctx, intervalDays }: { ctx: ServicePanelContext; intervalDays?: number }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const key = ['service', service.id, envId, 'drills']
  const drills = useQuery({
    queryKey: key,
    queryFn: () => api.drills(service.id, envId),
    refetchInterval: (q) => (q.state.data?.some((d) => d.status === 'running') ? 3000 : false),
  })
  const run = useMutation({
    mutationFn: () => api.runDrill(service.id, envId),
    onSuccess: () => {
      toast.success('Restore drill started')
      setTimeout(() => void qc.invalidateQueries({ queryKey: key }), 500)
    },
  })
  const last = drills.data?.[0]
  const every = intervalDays === -1 ? 'off' : `every ${intervalDays && intervalDays > 0 ? intervalDays : 7} days`
  return (
    <section className="rounded-[12px] bg-surface-2/60 p-3.5" aria-labelledby="drills-title">
      <div className="flex items-start gap-3">
        <FlaskConical className="mt-0.5 size-4 shrink-0 text-fg-muted" aria-hidden />
        <div className="min-w-0 flex-1">
          <h3 id="drills-title" className="text-[13px] font-medium">
            Restore drills <span className="font-normal text-fg-subtle">· {every}</span>
          </h3>
          <p className="mt-0.5 text-xs text-fg-muted">
            The latest backup is restored into a throwaway database (from the off-site copy when there is one) and checked.
            Production is not touched. A failure is sent to the project&apos;s webhooks.
          </p>
          {drills.isError && <ErrorState message={errorMessage(drills.error)} />}
          {last ? (
            <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
              <Badge tone={last.status === 'succeeded' ? 'success' : last.status === 'running' ? 'info' : 'danger'}>{last.status}</Badge>
              <span className="text-fg-muted">{relativeTime(last.startedAt)}</span>
              <span className="min-w-0 truncate text-fg-subtle">{last.detail}</span>
            </div>
          ) : (
            drills.data && <p className="mt-2 text-xs text-fg-subtle">No drill yet.</p>
          )}
        </div>
        <Button size="sm" onClick={() => run.mutate()} loading={run.isPending} disabled={last?.status === 'running'}>
          Run Restore Drill
        </Button>
      </div>
    </section>
  )
}
