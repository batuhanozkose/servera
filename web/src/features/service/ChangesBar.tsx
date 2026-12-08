import { Rocket, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { InfoTip } from '@/components/ui/InfoTip'
import { errorMessage } from '@/lib/api'
import type { PendingChanges } from '@/lib/pending'
import { useDiscardChanges, useServiceChanges } from '@/lib/queries'
import type { ServiceChanges, VariableChange } from '@/lib/types'

const sectionNames: Record<ServiceChanges['settings'][number], string> = {
  source: 'Source',
  build: 'Build',
  deploy: 'Deploy',
  networking: 'Networking',
  database: 'Extensions loaded at start',
}

const changeWords: Record<VariableChange['change'], string> = { added: 'added', edited: 'edited', removed: 'removed' }

/**
 * Saved, not deployed (experience.md, "Change"): what changed, by name, with the two ways
 * out: deploy it, or discard it and go back to what is running.
 */
export function ChangesBar({
  projectId,
  environmentId,
  serviceId,
  serviceName,
  pending,
  deploying,
  onDeploy,
  onDiscarded,
}: {
  projectId: string
  environmentId: string
  serviceId: string
  serviceName: string
  pending: PendingChanges
  deploying: boolean
  onDeploy: () => void
  onDiscarded: () => void
}) {
  const changes = useServiceChanges(serviceId, environmentId, true)
  const discard = useDiscardChanges(projectId, environmentId)
  const [confirm, setConfirm] = useState(false)
  const c = changes.data
  const own = c?.variables ?? []
  const shared = c?.shared ?? []
  const settings = c?.settings ?? []
  const restorableVars = own.length > 0 && !!c?.variablesRestorable
  const canDiscard = settings.length > 0 || restorableVars

  const items = [
    ...own.map((v) => ({ key: `v:${v.key}`, mono: v.key, text: changeWords[v.change] })),
    ...settings.map((s) => ({ key: `s:${s}`, mono: '', text: `${sectionNames[s]} settings` })),
    ...shared.map((v) => ({ key: `sh:${v.key}`, mono: v.key, text: `shared, ${changeWords[v.change]}` })),
  ]

  return (
    <div role="status" className="mx-6 mb-3 flex items-center gap-3 rounded-[14px] bg-change-soft py-1.5 pr-1.5 pl-4 text-[13px]">
      <span className="size-2 shrink-0 rounded-full bg-change" aria-hidden />
      <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
        <span className="shrink-0 font-semibold text-change">{pending.label || 'Changes saved'}</span>
        {items.length > 0 && (
          <ul className="flex min-w-0 gap-1 overflow-hidden" aria-label="Changes">
            {items.slice(0, 3).map((i) => (
              <li
                key={i.key}
                className="inline-flex shrink-0 items-center gap-1 rounded-full bg-surface/70 px-2 py-0.5 text-[11.5px] text-fg-muted"
              >
                {i.mono && <span className="font-mono font-medium text-fg">{i.mono}</span>}
                {i.text}
              </li>
            ))}
            {items.length > 3 && <li className="shrink-0 px-1 py-0.5 text-[11.5px] text-fg-muted">+{items.length - 3}</li>}
          </ul>
        )}
        {own.length > 0 && c && !c.variablesRestorable && (
          <InfoTip>
            These variable edits were made before Servera kept a copy of the running deployment&apos;s variables, so they
            cannot be discarded. Change them back by hand, or deploy.
          </InfoTip>
        )}
      </div>
      <span className="flex shrink-0 items-center gap-1">
        {canDiscard && (
          <button
            type="button"
            onClick={() => setConfirm(true)}
            className="inline-flex h-8 items-center gap-1.5 rounded-[10px] px-3 text-[13px] font-medium text-change transition-colors hover:bg-change-soft"
          >
            <Undo2 className="size-3.5" />
            Discard
          </button>
        )}
        <button
          type="button"
          onClick={onDeploy}
          disabled={deploying}
          className="inline-flex h-8 items-center gap-1.5 rounded-[10px] bg-change px-3.5 text-[13px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-60"
        >
          <Rocket className="size-3.5" />
          Deploy
        </button>
      </span>

      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={`Discard changes to ${serviceName}?`}
        description="The service goes back to the variables and settings of its running deployment. Nothing is redeployed."
        confirmLabel="Discard Changes"
        danger
        icon={<Undo2 />}
        loading={discard.isPending}
        onConfirm={() =>
          discard.mutate(serviceId, {
            onSuccess: () => {
              setConfirm(false)
              toast.success('Changes discarded')
              onDiscarded()
            },
            onError: (e) => toast.error(errorMessage(e)),
          })
        }
      >
        <ul className="flex flex-col divide-y divide-border rounded-[12px] bg-surface-2/60 px-3.5 text-left text-[13px] [&>li]:py-2">
          {restorableVars &&
            own.map((v) => (
              <li key={v.key} className="flex justify-between gap-3">
                <span className="truncate font-mono text-[12.5px]">{v.key}</span>
                <span className="text-fg-muted">{v.change === 'added' ? 'removed' : 'restored'}</span>
              </li>
            ))}
          {settings.map((s) => (
            <li key={s} className="flex justify-between gap-3">
              <span>{sectionNames[s]} settings</span>
              <span className="text-fg-muted">restored</span>
            </li>
          ))}
        </ul>
        {(shared.length > 0 || (own.length > 0 && !restorableVars)) && (
          <p className="mt-3 text-left text-[12.5px] leading-relaxed text-fg-muted">
            {own.length > 0 && !restorableVars &&
              'Variable edits made before this deployment kept a copy of its variables cannot be discarded; change them back by hand. '}
            {shared.length > 0 && 'Shared variables are not touched here: they belong to every service. Change them in Shared Variables.'}
          </p>
        )}
      </ConfirmDialog>
    </div>
  )
}
