import { ErrorState } from '@/components/ui/EmptyState'
import { InfoTip } from '@/components/ui/InfoTip'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { pendingChanges } from '@/lib/pending'
import { usePatchVariables, useServiceChanges, useVariables } from '@/lib/queries'
import type { VariablesPatch } from '@/lib/types'
import type { ReferenceSource } from '../variables/ReferencePicker'
import { VariablesEditor } from '../variables/VariablesEditor'
import type { ServicePanelContext } from './ServicePanel'

export function VariablesTab({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const q = useVariables(service.id, envId)
  const patch = usePatchVariables(service.id, envId)
  const changes = useServiceChanges(service.id, envId, pendingChanges(ctx.node).variables)
  const changed = Object.fromEntries((changes.data?.variables ?? []).map((c) => [c.key, c.change]))
  const sources: ReferenceSource[] = [
    { kind: 'shared', projectId: ctx.projectId, environmentId: envId },
    ...ctx.allServices
      .filter((s) => s.service.id !== service.id)
      .map((s): ReferenceSource => ({ kind: 'service', service: s.service, source: s.config.source, environmentId: envId })),
  ]

  const onPatch = async (p: VariablesPatch) => {
    await patch.mutateAsync(p)
    ctx.markPending()
  }

  return (
    <div className="flex flex-col gap-5 px-7 pt-5 pb-10">
      {q.isPending ? (
        <SkeletonRows rows={4} />
      ) : q.isError ? (
        <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
      ) : (
        <VariablesEditor
          variables={q.data.variables}
          resolved={q.data.resolved}
          provided={q.data.provided}
          slug={service.slug}
          warnings={q.data.warnings}
          onPatch={onPatch}
          saving={patch.isPending}
          referenceSources={sources}
          changed={changed}
          emptyHint="Configuration and secrets, encrypted at rest and injected at deploy."
          info={
            <InfoTip>
              Injected into the service at deploy time. Reference another service&apos;s variable with {'${{service.NAME}}'} and a
              shared one with {'${{shared.NAME}}'}.
            </InfoTip>
          }
        />
      )}
    </div>
  )
}
