import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Cloud, CloudOff, Server } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFlash, useFresh } from '@/lib/motion'
import { absoluteTime, bytes, relativeTime } from '@/lib/format'
import type { ControlPlaneBackup } from '@/lib/types'

const queryKey = ['settings', 'control-plane-backups'] as const

/** Backups of Servera's own database: daily automatic, plus "Back up now". */
export function ControlPlaneBackupsCard() {
  const list = useQuery({ queryKey, queryFn: api.controlPlaneBackups })
  const qc = useQueryClient()
  const [done, flashDone] = useFlash()
  const [all, setAll] = useState(false)
  const [fresh, markFresh] = useFresh(2400)
  const create = useMutation({
    mutationFn: api.createControlPlaneBackup,
    meta: { silent: true },
    onSuccess: (b) => {
      if (b.error) toast.error(b.error)
      else {
        flashDone()
        markFresh(b.location)
      }
      void qc.invalidateQueries({ queryKey })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  return (
    <div className="flex flex-col gap-4 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]">
      <div className="flex items-start gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-[12px] bg-surface-2 text-fg-muted">
          <Server className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[14px] font-semibold">Servera's own database</h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            Projects, settings and encrypted variables. Restoring them on a new server also needs{' '}
            <code className="font-mono text-[12px] text-fg">SERVERA_SECRET_KEY</code> from{' '}
            <code className="font-mono text-[12px] text-fg">/opt/servera/.env</code> — keep a copy outside the server.
          </p>
          <p className="mt-1 text-xs text-fg-subtle">Backed up automatically every day; the last 14 are kept.</p>
        </div>
        <DoneButton size="sm" loading={create.isPending} done={done} doneLabel="Backed Up" onClick={() => create.mutate()}>
          Back Up Now
        </DoneButton>
      </div>
      {list.isPending ? (
        <SkeletonRows rows={2} />
      ) : list.isError ? (
        <ErrorState message={errorMessage(list.error)} onRetry={() => void list.refetch()} />
      ) : list.data.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border px-3 py-4 text-center text-[13px] text-fg-muted">
          No backups yet. The first one runs within a day, or back up now.
        </p>
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/50 shadow-[inset_0_0_0_1px_var(--border)]">
          {(all ? list.data : list.data.slice(0, 5)).map((b) => (
            <li key={b.location} className={cn('flex items-center gap-3 px-4 py-2.5 text-[13px]', fresh === b.location && 'animate-row-fresh')}>
              <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)} className="flex-1">
                {relativeTime(b.createdAt)}
              </time>
              {b.error && (
                <span className="max-w-[45%] truncate text-xs text-danger" title={b.error}>
                  {b.error}
                </span>
              )}
              <span className="text-xs text-fg-muted tabular-nums">{bytes(b.sizeBytes)}</span>
              <OffsiteState backup={b} />
            </li>
          ))}
          {list.data.length > 5 && (
            <li>
              <button type="button" onClick={() => setAll((a) => !a)} className="w-full px-4 py-2.5 text-left text-[12.5px] font-medium text-fg-muted hover:text-fg">
                {all ? 'Show fewer' : `Show all ${list.data.length}`}
              </button>
            </li>
          )}
        </ul>
      )}
    </div>
  )
}

function OffsiteState({ backup: b }: { backup: ControlPlaneBackup }) {
  if (b.offsite === 'uploaded') {
    return (
      <Tooltip content="Encrypted copy stored off-site">
        <span tabIndex={0} className="inline-flex rounded-md">
          <Badge tone="success">
            <Cloud className="size-3" /> Off-site
          </Badge>
        </span>
      </Tooltip>
    )
  }
  if (b.offsite === 'failed') {
    return (
      <Tooltip content={b.error || 'The off-site upload failed'}>
        <span tabIndex={0} className="inline-flex rounded-md">
          <Badge tone="danger">
            <Cloud className="size-3" /> Off-site failed
          </Badge>
        </span>
      </Tooltip>
    )
  }
  return (
    <Tooltip content="Stored on this server only">
      <span tabIndex={0} aria-label="Local only" className="inline-flex text-fg-subtle">
        <CloudOff className="size-3.5" />
      </span>
    </Tooltip>
  )
}
