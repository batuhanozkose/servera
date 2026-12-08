import { Ellipsis, Undo2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { errorMessage } from '@/lib/api'
import { pluralize } from '@/lib/format'
import { isTypingTarget } from '@/lib/platform'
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
  const count = waiting.length
  // ⇧↵ deploys what waits, from anywhere on the canvas (not while typing or in a dialog).
  useEffect(() => {
    if (count === 0) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Enter' || !e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return
      if (isTypingTarget(e.target) || document.querySelector('[role="dialog"],[role="menu"]')) return
      e.preventDefault()
      document.querySelector<HTMLButtonElement>('[aria-keyshortcuts="Shift+Enter"]')?.click()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [count])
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

  const total = waiting.reduce((n, s) => n + pendingChanges(s).count, 0)

  return (
    <div
      role="status"
      className="absolute top-4 left-4 z-30 flex items-center gap-2 rounded-[14px] bg-[color-mix(in_srgb,var(--change)_8%,var(--material))] py-1.5 pr-1.5 pl-4 shadow-[0_0_0_1px_color-mix(in_srgb,var(--change)_45%,transparent),0_14px_40px_-12px_color-mix(in_srgb,var(--change)_50%,transparent)] backdrop-blur-xl backdrop-saturate-150 animate-rise"
    >
      <p className="mr-3 text-[14px] font-semibold whitespace-nowrap text-change">
        Apply {pluralize(total, 'change')}
      </p>
      <MenuRoot>
        <MenuTrigger className="inline-flex h-8 items-center rounded-[10px] px-3 text-[13px] font-medium text-fg shadow-[inset_0_0_0_1px_var(--border-strong)] transition-colors hover:bg-surface-2">
          Details
        </MenuTrigger>
        <MenuContent align="start" className="min-w-60">
          <MenuLabel>Waiting for a deploy</MenuLabel>
          {waiting.map((s) => {
            const p = pendingChanges(s)
            return (
              <MenuItem key={s.service.id} onSelect={() => onSelect(s.service.id)}>
                <span className="flex-1">{s.service.name}</span>
                <span className="text-[12px] text-change">{pluralize(p.count, 'change')}</span>
              </MenuItem>
            )
          })}
        </MenuContent>
      </MenuRoot>
      <button
        type="button"
        onClick={() => void deployAll()}
        disabled={deploying}
        aria-keyshortcuts="Shift+Enter"
        className="inline-flex h-8 shrink-0 items-center gap-2 rounded-[10px] bg-change px-3.5 text-[13px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-60"
      >
        {deploying ? 'Deploying…' : 'Deploy'}
        <kbd className="font-sans text-[11.5px] font-medium opacity-75">⇧↵</kbd>
      </button>
      <MenuRoot>
        <MenuTrigger
          aria-label="More"
          className="inline-flex size-8 items-center justify-center rounded-[10px] text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg"
        >
          <Ellipsis className="size-4" />
        </MenuTrigger>
        <MenuContent align="end">
          <MenuItem icon={<Undo2 />} danger onSelect={() => setConfirm(true)}>
            Discard All Changes…
          </MenuItem>
        </MenuContent>
      </MenuRoot>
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
