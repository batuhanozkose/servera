import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Archive, ArchiveRestore, DatabaseZap } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { absoluteTime, bytes, relativeTime } from '@/lib/format'
import { keys, useBackups } from '@/lib/queries'
import { backupStatusInfo } from '@/lib/status'
import type { Backup } from '@/lib/types'
import type { ServicePanelContext } from './ServicePanel'

const IMPORTABLE = new Set(['postgres', 'mongo'])

export function BackupsTab({ ctx }: { ctx: ServicePanelContext }) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  const backups = useBackups(service.id, envId)
  const qc = useQueryClient()
  const [restoreTarget, setRestoreTarget] = useState<Backup | null>(null)
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.backups(service.id, envId) })

  const create = useMutation({
    mutationFn: () => api.createBackup(service.id, envId),
    onSuccess: (b) => {
      if (b.status === 'failed') toast.error(`Backup failed: ${b.statusDetail}`)
      else toast.success('Backup completed')
      refresh()
    },
    onError: refresh,
  })
  const restore = useMutation({
    mutationFn: (b: Backup) => api.restoreBackup(b.id),
    onSuccess: () => {
      setRestoreTarget(null)
      toast.success('Backup restored')
      refresh()
    },
    onError: refresh,
  })

  return (
    <div className="flex flex-col gap-6 p-5">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h3 className="text-[14px] font-semibold tracking-tight">Backups</h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            {config.backup.schedule ? (
              <>
                Scheduled <code className="font-mono text-[12px]">{config.backup.schedule}</code>, kept for{' '}
                {config.backup.retentionDays ?? 14} days. Change it in Settings.
              </>
            ) : (
              'No schedule configured. Set one in Settings to back up automatically.'
            )}
          </p>
        </div>
        <Button variant="primary" icon={<Archive className="size-3.5" />} loading={create.isPending} onClick={() => create.mutate()}>
          Back up now
        </Button>
      </div>

      {backups.isPending ? (
        <SkeletonRows rows={3} />
      ) : backups.isError ? (
        <ErrorState message={errorMessage(backups.error)} onRetry={() => void backups.refetch()} />
      ) : backups.data.length === 0 ? (
        <EmptyState
          icon={<Archive className="size-5" />}
          title="No backups yet"
          description="Take a manual backup now, or wait for the schedule to run."
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {backups.data.map((b) => (
            <li key={b.id} className="flex items-center gap-3 px-3 py-2.5">
              <StatusBadge info={backupStatusInfo(b.status)} className="w-[92px] justify-start" />
              <div className="min-w-0 flex-1">
                <p className="text-[13px]">
                  <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)}>
                    {relativeTime(b.createdAt)}
                  </time>
                  {b.sizeBytes > 0 && <span className="text-fg-muted"> · {bytes(b.sizeBytes)}</span>}
                </p>
                {b.statusDetail && <p className="truncate text-xs text-danger" title={b.statusDetail}>{b.statusDetail}</p>}
              </div>
              <Badge>{b.trigger}</Badge>
              <Button
                size="sm"
                variant="outline"
                icon={<ArchiveRestore className="size-3.5" />}
                disabled={b.status !== 'succeeded'}
                onClick={() => setRestoreTarget(b)}
              >
                Restore
              </Button>
            </li>
          ))}
        </ul>
      )}

      {IMPORTABLE.has(service.template) && <ImportDataSection ctx={ctx} onDone={refresh} />}

      <ConfirmDialog
        open={restoreTarget !== null}
        onOpenChange={(o) => !o && setRestoreTarget(null)}
        title="Restore this backup?"
        description={
          restoreTarget
            ? `The database is replaced with the backup from ${absoluteTime(restoreTarget.createdAt)}. A safety backup of the current data is taken first, so you can undo this by restoring it.`
            : undefined
        }
        confirmLabel="Restore backup"
        danger
        loading={restore.isPending}
        onConfirm={() => restoreTarget && restore.mutate(restoreTarget)}
      />
    </div>
  )
}

function ImportDataSection({ ctx, onDone }: { ctx: ServicePanelContext; onDone: () => void }) {
  const { service } = ctx.node
  const [url, setUrl] = useState('')
  const [confirm, setConfirm] = useState(false)
  const engine = service.template === 'mongo' ? 'MongoDB' : 'PostgreSQL'
  const importData = useMutation({
    mutationFn: () => api.importData(service.id, ctx.environment.id, url.trim()),
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(false)
      setUrl('')
      toast.success('Data imported')
      onDone()
    },
    onError: (err) => {
      setConfirm(false)
      toast.error(`Import failed: ${errorMessage(err)}`)
      onDone()
    },
  })

  return (
    <section className="flex flex-col gap-3 rounded-lg border border-border p-4" aria-labelledby="import-data-title">
      <div className="flex items-start gap-3">
        <DatabaseZap className="mt-0.5 size-4 text-fg-muted" aria-hidden />
        <div>
          <h3 id="import-data-title" className="text-[14px] font-semibold tracking-tight">
            Import data from URL
          </h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            Copy a whole {engine} database from a connection URL into this service. The URL is used once and never
            stored. On Railway, use the <code className="font-mono text-[12px]">DATABASE_PUBLIC_URL</code> variable of the
            source database.
          </p>
        </div>
      </div>
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setConfirm(true)
        }}
      >
        <Field label="Source connection URL" htmlFor="import-url" className="flex-1">
          <Input
            id="import-url"
            type="password"
            autoComplete="off"
            spellCheck={false}
            placeholder={service.template === 'mongo' ? 'mongodb://user:password@host:port' : 'postgresql://user:password@host:port/db'}
            value={url}
            disabled={importData.isPending}
            onChange={(e) => setUrl(e.target.value)}
          />
        </Field>
        <Button type="submit" disabled={!url.trim()} loading={importData.isPending}>
          Import data
        </Button>
      </form>
      {importData.isPending && (
        <p className="text-xs text-fg-muted" role="status">
          Importing… This can take several minutes for large databases. Keep this panel open to see the result.
        </p>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => !importData.isPending && setConfirm(o)}
        title="Replace this database's data?"
        description={`All current data in ${service.name} is replaced with the data from the source database. A safety backup is taken first.`}
        confirmLabel="Import and replace"
        danger
        loading={importData.isPending}
        onConfirm={() => importData.mutate()}
      />
    </section>
  )
}
