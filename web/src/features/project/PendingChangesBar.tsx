import { Rocket, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { errorMessage } from '@/lib/api'
import { pendingChanges } from '@/lib/pending'
import { useDeploy, useDiscardChanges } from '@/lib/queries'
import { isInProgress } from '@/lib/status'
import type { CanvasService } from '@/lib/types'

/**
 * Saved but not deployed (experience.md, "Change"): a blue bar over the canvas names the
 * services waiting for a deploy and deploys them in one go.
 */
export function PendingChangesBar({
  projectId,
  environmentId,
  services,
  onSelect,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
  onSelect: (id: string) => void
}) {
  const deploy = useDeploy(projectId, environmentId)
  const discard = useDiscardChanges(projectId, environmentId)
  const [deploying, setDeploying] = useState(false)
  const [discarding, setDiscarding] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const waiting = services.filter((s) => pendingChanges(s).any && !isInProgress(s.deployment?.status ?? ''))
  if (waiting.length === 0) return null

  const deployAll = async () => {
    setDeploying(true)
    const results = await Promise.allSettled(waiting.map((s) => deploy.mutateAsync(s.service.id)))
    setDeploying(false)
    const failed = results.filter((r) => r.status === 'rejected')
    if (failed.length > 0) toast.error(errorMessage((failed[0] as PromiseRejectedResult).reason))
    else toast.success(waiting.length === 1 ? `Deploying ${waiting[0].service.name}` : `Deploying ${waiting.length} services`)
  }

  const discardAll = async () => {
    setDiscarding(true)
    const results = await Promise.allSettled(waiting.map((s) => discard.mutateAsync(s.service.id)))
    setDiscarding(false)
    setConfirm(false)
    const failed = results
      .map((r, i) => ({ r, name: waiting[i].service.name }))
      .filter((x) => x.r.status === 'rejected')
    if (failed.length > 0) {
      const f = failed[0]
      toast.error(`${f.name}: ${errorMessage((f.r as PromiseRejectedResult).reason)}`)
    } else toast.success('Changes discarded')
  }

  return (
    <div
      role="status"
      className="absolute top-4 left-4 z-30 flex max-w-[min(560px,calc(100%-2rem))] items-center gap-3 rounded-[14px] bg-material py-1.5 pr-1.5 pl-4 shadow-[0_0_0_1px_color-mix(in_srgb,var(--change)_55%,transparent),0_14px_36px_-14px_color-mix(in_srgb,var(--change)_55%,transparent)] backdrop-blur-xl backdrop-saturate-150 animate-rise"
    >
      <span className="relative inline-flex size-2 shrink-0" aria-hidden>
        <span className="absolute inset-0 rounded-full bg-change animate-pulse-dot" />
        <span className="relative size-2 rounded-full bg-change" />
      </span>
      <p className="min-w-0 truncate text-[13px]">
        <span className="font-semibold">
          {waiting.length === 1 ? '1 change to deploy' : `${waiting.length} services have changes to deploy`}
        </span>
        <span className="text-fg-muted">
          {' · '}
          {waiting.map((s, i) => (
            <span key={s.service.id}>
              {i > 0 && ', '}
              <button
                type="button"
                className="hover:text-fg hover:underline"
                onClick={() => onSelect(s.service.id)}
              >
                {s.service.name}
              </button>
            </span>
          ))}
        </span>
      </p>
      <button
        type="button"
        onClick={() => setConfirm(true)}
        className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[10px] px-3 text-[13px] font-medium text-change transition-colors hover:bg-change-soft"
      >
        <Undo2 className="size-3.5" />
        Discard
      </button>
      <button
        type="button"
        onClick={() => void deployAll()}
        disabled={deploying}
        className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[10px] bg-change px-3.5 text-[13px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-60"
      >
        <Rocket className="size-3.5" />
        {deploying ? 'Deploying…' : 'Deploy'}
      </button>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={waiting.length === 1 ? `Discard changes to ${waiting[0].service.name}?` : `Discard changes to ${waiting.length} services?`}
        description="Each service goes back to the variables and settings of its running deployment. Shared variables are not touched. Nothing is redeployed."
        confirmLabel="Discard Changes"
        danger
        icon={<Undo2 />}
        loading={discarding}
        onConfirm={() => void discardAll()}
      />
    </div>
  )
}
