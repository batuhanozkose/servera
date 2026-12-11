import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Environment } from '@/lib/types'
import { NewEnvironmentDialog } from '../EnvironmentSwitcher'
import { SectionHeader } from './SettingsPage'

/** The project's environments: add one, rename one, delete one (never the last). */
export function EnvironmentsSection({
  projectId,
  environments,
  current,
}: {
  projectId: string
  environments: Environment[]
  current: Environment
}) {
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [deleting, setDeleting] = useState<Environment | null>(null)
  const qc = useQueryClient()
  const [fresh, markFresh] = useFresh()
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.project(projectId) })
  const rename = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string }) => api.renameEnvironment(projectId, id, name),
    onSuccess: (_d, v) => {
      refresh()
      setEditing(null)
      markFresh(v.id)
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const del = useMutation({
    mutationFn: (e: Environment) => api.deleteEnvironment(projectId, e.id, e.name),
    onSuccess: (_d, e) => {
      setDeleting(null)
      withViewTransition(() => qc.setQueryData<{ project: unknown; environments: Environment[] }>(keys.project(projectId), (d) => (d ? { ...d, environments: d.environments.filter((x) => x.id !== e.id) } : d)))
      refresh()
    },
  })

  return (
    <>
      <SectionHeader
        title="Environments"
        info="Separate copies of the project, each with its own services, variables, databases, buckets and domains."
        action={
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setCreating(true)}>
            New Environment
          </Button>
        }
      />
      <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
        {environments.map((e) => (
          <li key={e.id} style={{ viewTransitionName: `env-${e.id}` }} className={cn('flex min-h-[60px] items-center gap-3 px-5', fresh === e.id && 'animate-row-fresh')}>
            {editing === e.id ? (
              <form
                className="flex flex-1 items-center gap-2"
                onSubmit={(ev) => {
                  ev.preventDefault()
                  if (name.trim()) rename.mutate({ id: e.id, name: name.trim() })
                }}
              >
                <Input autoFocus value={name} onChange={(ev) => setName(ev.target.value)} maxLength={60} className="max-w-xs" />
                <IconButton label="Save" type="submit" disabled={!name.trim() || rename.isPending}>
                  <Check className="size-4" />
                </IconButton>
                <IconButton label="Cancel" onClick={() => setEditing(null)}>
                  <X className="size-4" />
                </IconButton>
              </form>
            ) : (
              <>
                <div className="min-w-0 flex-1">
                  <p className="flex items-center gap-2 text-[14.5px] font-medium">
                    {e.name}
                    {e.id === current.id && (
                      <span className="rounded-[6px] bg-surface-3 px-1.5 py-0.5 text-[11px] font-semibold text-fg-muted">In view</span>
                    )}
                  </p>
                  <p className="mt-0.5 truncate text-[12.5px] text-fg-subtle">
                    {e.preview ? `Preview of pull request #${e.preview.number}, ${e.preview.title} · ` : ''}Created {relativeTime(e.createdAt)}
                  </p>
                </div>
                <IconButton
                  label={`Rename ${e.name}`}
                  onClick={() => {
                    setEditing(e.id)
                    setName(e.name)
                  }}
                >
                  <Pencil className="size-4" />
                </IconButton>
                <IconButton
                  label={environments.length <= 1 ? 'A project keeps at least one environment' : `Delete ${e.name}`}
                  disabled={environments.length <= 1}
                  onClick={() => setDeleting(e)}
                >
                  <Trash2 className="size-4" />
                </IconButton>
              </>
            )}
          </li>
        ))}
      </ul>

      <NewEnvironmentDialog
        open={creating}
        onOpenChange={setCreating}
        projectId={projectId}
        environments={environments}
        defaultFrom={current.id}
        onCreated={(envId) => markFresh(envId)}
      />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && setDeleting(null)}
        title={`Delete ${deleting?.name}?`}
        description={
          deleting?.preview
            ? `Its deployments stop and its data is removed, without a backup. Pull request #${deleting.preview.number} gets no new preview until it is reopened.`
            : 'Its deployments stop and its volumes, variables and domains are removed. Running databases are backed up first.'
        }
        confirmLabel="Delete Environment"
        confirmText={deleting?.name}
        danger
        loading={del.isPending}
        onConfirm={() => deleting && del.mutate(deleting)}
      />
    </>
  )
}
