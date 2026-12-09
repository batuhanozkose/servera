import { useState } from 'react'
import { ErrorState } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { usePatchSharedVariables, useSharedVariables } from '@/lib/queries'
import type { Environment } from '@/lib/types'
import { VariablesEditor } from '../../variables/VariablesEditor'
import { SectionHeader } from './SettingsPage'

/** Shared variables, per environment: the one in view first, any other a click away. */
export function SharedVariablesSection({
  projectId,
  environments,
  initial,
}: {
  projectId: string
  environments: Environment[]
  initial: Environment
}) {
  const [envId, setEnvId] = useState(initial.id)
  const env = environments.find((e) => e.id === envId) ?? initial
  return (
    <>
      <SectionHeader
        title="Shared Variables"
        info={
          <>
            Every service in the environment receives these. A service variable with the same name wins; reference one with{' '}
            <code>{'${{shared.NAME}}'}</code>. Changes apply on the next deploy.
          </>
        }
      />
      {environments.length > 1 && (
        <div role="tablist" aria-label="Environment" className="mb-5 inline-flex gap-1 rounded-[11px] bg-surface-2/70 p-1">
          {environments.map((e) => (
            <button
              key={e.id}
              type="button"
              role="tab"
              aria-selected={e.id === env.id}
              onClick={() => setEnvId(e.id)}
              className={cn(
                'h-8 rounded-[8px] px-3.5 text-[13px] font-medium transition-colors',
                e.id === env.id ? 'bg-surface text-fg shadow-[0_1px_2px_rgb(0_0_0/0.2)]' : 'text-fg-muted hover:text-fg',
              )}
            >
              {e.name}
            </button>
          ))}
        </div>
      )}
      <SharedEditor key={env.id} projectId={projectId} environment={env} />
    </>
  )
}

function SharedEditor({ projectId, environment }: { projectId: string; environment: Environment }) {
  const q = useSharedVariables(projectId, environment.id)
  const patch = usePatchSharedVariables(projectId, environment.id)
  if (q.isPending) return <SkeletonRows rows={3} />
  if (q.isError) return <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
  return (
    <VariablesEditor
      variables={q.data.variables}
      onPatch={(p) => patch.mutateAsync(p)}
      saving={patch.isPending}
      references={{ projectId, environmentId: environment.id }}
      emptyHint={`No shared variables in ${environment.name} yet.`}
    />
  )
}
