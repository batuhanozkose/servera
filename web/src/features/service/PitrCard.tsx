import { useMutation, useQueryClient } from '@tanstack/react-query'
import { History, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { absoluteTime, relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { RecoveryInfo } from '@/lib/types'
import type { ServicePanelContext } from './ServicePanel'

/** Formats a Date for <input type="datetime-local"> in the browser's local time zone, to the second. */
function toLocalInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

/**
 * Point-in-time recovery: restores the latest base backup (Postgres) or dump (MySQL, MariaDB)
 * before the chosen time, then replays the archived WAL or binary log up to it, into a NEW service.
 * The source database is never touched.
 */
export function PitrCard({
  ctx,
  recovery,
  recoveryError,
}: {
  ctx: ServicePanelContext
  recovery: RecoveryInfo | undefined
  recoveryError: unknown
}) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const mysql = service.template === 'mysql' || service.template === 'mariadb'
  // Turned on, waiting for the deploy that restarts MariaDB with it.
  const binlogStaged = service.template === 'mariadb' && /--log-bin/.test(ctx.node.config.deploy.startCommand ?? '')
  const enable = useMutation({
    mutationFn: () => api.dbAction(service.id, envId, 'enable-binlog'),
    meta: { silent: true },
    onSuccess: (r) => {
      ctx.markPending()
      toast.info(r.message)
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const [target, setTarget] = useState('')
  const [confirm, setConfirm] = useState(false)
  // "Now" as of the last interaction with the picker (render must stay pure).
  const [now, setNow] = useState(() => Date.now())
  const qc = useQueryClient()

  const restore = useMutation({
    mutationFn: (iso: string) => api.pointInTimeRestore(service.id, envId, iso),
    meta: { silent: true },
    onSuccess: async (svc) => {
      setConfirm(false)
      toast.success(`${svc.name} created`, { description: 'The original database was not changed.' })
      await qc.refetchQueries({ queryKey: keys.canvas(ctx.projectId, envId) })
      ctx.selectService(svc.id)
    },
    onError: (err) => {
      setConfirm(false)
      toast.error(errorMessage(err))
    },
  })

  if (recoveryError) return <ErrorState message={errorMessage(recoveryError)} />
  if (!recovery) return <Skeleton className="h-40 w-full rounded-lg" />

  const earliest = recovery.earliest ? new Date(recovery.earliest) : null
  const wal = recovery.walShipping
  const targetDate = target ? new Date(target) : null
  const targetError =
    targetDate && earliest && targetDate < earliest
      ? mysql
        ? 'This is before the earliest backup with a log position.'
        : 'This is before the earliest base backup.'
      : targetDate && targetDate.getTime() > now + 60_000
        ? 'The target time is in the future.'
        : null

  return (
    <section className="flex flex-col gap-4 rounded-[12px] bg-surface-2/60 p-4" aria-labelledby="pitr-title">
      <div className="flex items-start gap-3">
        <History className="mt-0.5 size-4 text-fg-muted" aria-hidden />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h3 id="pitr-title" className="text-[14px] font-semibold tracking-tight">
              Point-in-time recovery
            </h3>
            <Badge tone={recovery.pitr ? 'success' : 'neutral'}>{recovery.pitr ? 'Enabled' : 'Not available'}</Badge>
          </div>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            Restore the database as it was at any second since the earliest {mysql ? 'backup taken with its binary log on' : 'base backup'}. The result is a new
            service; this one keeps running unchanged.
          </p>
        </div>
      </div>

      {!recovery.pitr && mysql ? (
        <div className="flex items-center gap-3 rounded-[12px] bg-surface-2 px-3 py-2.5 text-[13px] text-fg-muted">
          <p className="min-w-0 flex-1">
            {service.template === 'mariadb' && !recovery.binlog?.enabled && binlogStaged
              ? 'The binary log turns on with the next deploy; it is copied every minute from then on, and the next backup starts the window.'
              : service.template === 'mariadb' && !recovery.binlog?.enabled
                ? 'MariaDB writes no binary log yet, and recovery to a time replays it. Turning it on restarts the database with the next deploy.'
              : recovery.binlog?.error
                ? `The binary log could not be copied: ${recovery.binlog.error}`
                : 'The binary log is copied every minute; the first copy has not run yet.'}
          </p>
          {service.template === 'mariadb' && !recovery.binlog?.enabled && !binlogStaged && (
            <Button size="sm" variant="primary" loading={enable.isPending} onClick={() => enable.mutate()}>
              Turn On
            </Button>
          )}
        </div>
      ) : !recovery.pitr ? (
        <p className="rounded-[12px] bg-surface-2 px-3 py-2.5 text-[13px] text-fg-muted">
          This database was created before WAL archiving existed, so it cannot be restored to a point in time. To
          enable it, create a new PostgreSQL service and move the data into it from a backup (for example with
          “Import data from URL” below).
        </p>
      ) : (
        <>
          <dl className="grid grid-cols-2 gap-3 text-[13px]">
            <div className="rounded-[12px] bg-surface-2/60 px-3 py-2.5">
              <dt className="text-xs text-fg-muted">Restorable window</dt>
              <dd className="mt-0.5">
                {earliest ? (
                  <>
                    <span title={absoluteTime(recovery.earliest)}>{absoluteTime(recovery.earliest)}</span> → now
                  </>
                ) : (
                  <span className="text-warning">
                    {mysql ? 'No backup with a log position yet. Back Up Now starts the window.' : 'No base backup yet. Take one to start the window.'}
                  </span>
                )}
              </dd>
            </div>
            <div className="rounded-[12px] bg-surface-2/60 px-3 py-2.5">
              <dt className="text-xs text-fg-muted">{mysql ? 'Binary log' : 'WAL shipping'}</dt>
              <dd className="mt-0.5">
                {mysql ? (
                  <>
                    <span title={recovery.latest ? `Last change copied: ${absoluteTime(recovery.latest)}` : undefined}>
                      {recovery.binlog?.shippedAt ? `Last copied ${relativeTime(recovery.binlog.shippedAt)}` : 'Nothing copied yet'}
                    </span>
                    <span className="block text-xs text-fg-subtle">{recovery.offsite ? 'Every minute, also off-site' : 'Every minute, on this server only'}</span>
                    {recovery.binlog?.error && (
                      <span className="mt-1 flex items-start gap-1 text-xs text-danger" role="alert">
                        <TriangleAlert className="mt-0.5 size-3 shrink-0" />
                        {recovery.binlog.error}
                      </span>
                    )}
                  </>
                ) : !recovery.offsite ? (
                  <span className="text-fg-muted">Local archive only (no off-site target)</span>
                ) : !wal ? (
                  <span className="text-fg-muted">Nothing shipped yet</span>
                ) : (
                  <>
                    <span title={absoluteTime(wal.lastShippedAt)}>
                      Last shipped {wal.lastShippedAt ? relativeTime(wal.lastShippedAt) : 'never'}
                    </span>
                    {wal.lastShipped && (
                      <span className="block truncate font-mono text-[11px] text-fg-subtle" title={wal.lastShipped}>
                        {wal.lastShipped}
                      </span>
                    )}
                    {wal.lastError && (
                      <span className="mt-1 flex items-start gap-1 text-xs text-danger" role="alert">
                        <TriangleAlert className="mt-0.5 size-3 shrink-0" />
                        {wal.lastError}
                      </span>
                    )}
                  </>
                )}
              </dd>
            </div>
          </dl>

          <form
            className="flex items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (targetDate && !targetError) setConfirm(true)
            }}
          >
            <Field
              label={`Restore to (your local time, ${Intl.DateTimeFormat().resolvedOptions().timeZone})`}
              htmlFor="pitr-time"
              className="flex-1"
              error={targetError ?? undefined}
            >
              <Input
                id="pitr-time"
                type="datetime-local"
                step={1}
                min={earliest ? toLocalInput(earliest) : undefined}
                max={toLocalInput(new Date(now))}
                value={target}
                disabled={!earliest || restore.isPending}
                aria-invalid={!!targetError || undefined}
                onFocus={() => setNow(Date.now())}
                onChange={(e) => {
                  setNow(Date.now())
                  setTarget(e.target.value)
                }}
              />
            </Field>
            <Button
              type="submit"
              variant="primary"
              disabled={!targetDate || !!targetError || !earliest}
              loading={restore.isPending}
              className={targetError ? 'mb-[22px]' : undefined}
            >
              Restore to New Database
            </Button>
          </form>
          {restore.isPending && (
            <p className="text-xs text-fg-muted" role="status">
              {mysql
                ? 'Restoring… A new database starts, the backup is loaded, and the binary log is replayed up to the target second. This can take several minutes; keep this panel open.'
                : 'Restoring… The base backup is copied and WAL is replayed up to the target time. This can take several minutes; keep this panel open.'}
            </p>
          )}
        </>
      )}

      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => !restore.isPending && setConfirm(o)}
        title="Restore to a new database?"
        description={
          targetDate
            ? `A new service “${service.name} (restored …)” is created with the data as of ${targetDate.toLocaleString()}. ${service.name} is not changed.`
            : undefined
        }
        confirmLabel="Restore to new database"
        loading={restore.isPending}
        onConfirm={() => targetDate && restore.mutate(targetDate.toISOString())}
      />
    </section>
  )
}
