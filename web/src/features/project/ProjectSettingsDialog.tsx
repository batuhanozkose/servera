import * as RD from '@radix-ui/react-dialog'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input, Textarea } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from '@/components/ui/Tabs'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { keys, usePatchSharedVariables, useSharedVariables } from '@/lib/queries'
import type { Environment, Project } from '@/lib/types'
import { VariablesEditor } from '../variables/VariablesEditor'
import { WebhooksSettings } from './WebhooksSettings'

export function ProjectSettingsDialog({
  open,
  onOpenChange,
  project,
  environments,
  environment,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  project: Project
  environments: Environment[]
  environment: Environment
}) {
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <RD.Portal>
        <RD.Overlay className="fixed inset-0 z-50 bg-overlay animate-fade-in" />
        <RD.Content
          aria-describedby={undefined}
          className="fixed top-[6vh] left-1/2 z-50 flex max-h-[88vh] w-[calc(100vw-2rem)] max-w-3xl -translate-x-1/2 flex-col rounded-[16px] bg-surface shadow-pop animate-fade-in focus:outline-none"
        >
          <div className="flex items-center justify-between px-5 pt-4">
            <RD.Title className="text-[15px] font-semibold tracking-tight">Project settings</RD.Title>
            <RD.Close
              aria-label="Close"
              className="inline-flex size-7 items-center justify-center rounded-md text-fg-muted hover:bg-surface-2 hover:text-fg"
            >
              <X className="size-4" />
            </RD.Close>
          </div>
          <TabsRoot defaultValue="general" className="flex min-h-0 flex-1 flex-col">
            <TabsList label="Project settings sections" className="px-4">
              <TabsTrigger value="general">General</TabsTrigger>
              <TabsTrigger value="shared">Shared variables</TabsTrigger>
              <TabsTrigger value="environments">Environments</TabsTrigger>
              <TabsTrigger value="webhooks">Webhooks</TabsTrigger>
              <TabsTrigger value="danger">Danger</TabsTrigger>
            </TabsList>
            <div className="min-h-0 flex-1 overflow-y-auto p-5">
              <TabsContent value="general">
                <GeneralSettings project={project} />
              </TabsContent>
              <TabsContent value="shared">
                <SharedVariablesSettings projectId={project.id} environment={environment} />
              </TabsContent>
              <TabsContent value="environments">
                <ul className="divide-y divide-border rounded-[12px] bg-surface-2/60">
                  {environments.map((e) => (
                    <li key={e.id} className="flex items-center justify-between px-3 py-2.5 text-[13px]">
                      <span className="font-medium">
                        {e.name}
                        {e.id === environment.id && <span className="ml-2 text-xs text-accent-text">current</span>}
                      </span>
                      <span className="text-xs text-fg-muted">created {relativeTime(e.createdAt)}</span>
                    </li>
                  ))}
                </ul>
                <p className="mt-3 text-xs text-fg-subtle">Create environments from the environment switcher in the top bar.</p>
              </TabsContent>
              <TabsContent value="webhooks">
                <WebhooksSettings projectId={project.id} />
              </TabsContent>
              <TabsContent value="danger">
                <DangerZone project={project} onDeleted={() => onOpenChange(false)} />
              </TabsContent>
            </div>
          </TabsRoot>
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}

export function GeneralSettings({ project }: { project: Project }) {
  const [name, setName] = useState(project.name)
  const [description, setDescription] = useState(project.description)
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: () => api.updateProject(project.id, { name: name.trim(), description }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.project(project.id) })
      void qc.invalidateQueries({ queryKey: keys.projects })
      toast.success('Project updated')
    },
  })
  const dirty = name.trim() !== project.name || description !== project.description
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div className="flex flex-col gap-5 rounded-[18px] bg-surface-2/60 p-6">
        <Field label="Name" htmlFor="ps-name">
          <Input id="ps-name" required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Description" htmlFor="ps-desc">
          <Textarea id="ps-desc" rows={3} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        <Field label="Project ID" htmlFor="ps-id">
          <Input id="ps-id" readOnly value={project.id} className="font-mono text-fg-muted" />
        </Field>
      </div>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" disabled={!dirty || !name.trim()} loading={save.isPending}>
          Save Changes
        </Button>
      </div>
    </form>
  )
}

export function SharedVariablesSettings({ projectId, environment }: { projectId: string; environment: Environment }) {
  const q = useSharedVariables(projectId, environment.id)
  const patch = usePatchSharedVariables(projectId, environment.id)
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px] text-fg-muted">
        Shared variables are available to every service in <span className="font-medium text-fg">{environment.name}</span>.
        Service variables with the same name win. Reference one explicitly with{' '}
        <code className="rounded bg-surface-2 px-1 font-mono text-[12px]">{'${{shared.NAME}}'}</code>. Changes apply on the
        next deploy.
      </p>
      {q.isPending ? (
        <SkeletonRows rows={3} />
      ) : q.isError ? (
        <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
      ) : (
        <VariablesEditor
          variables={q.data.variables}
          onPatch={(p) => patch.mutateAsync(p)}
          saving={patch.isPending}
          emptyHint="Define values every service in this environment should receive, like a shared API key."
        />
      )}
    </div>
  )
}

export function DangerZone({ project, onDeleted }: { project: Project; onDeleted: () => void }) {
  const [open, setOpen] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const del = useMutation({
    mutationFn: () => api.deleteProject(project.id, project.name),
    onSuccess: () => {
      setOpen(false)
      onDeleted()
      void qc.invalidateQueries({ queryKey: keys.projects })
      toast.success(`${project.name} deleted`)
      void navigate({ to: '/' })
    },
  })
  return (
    <section>
      <h3 className="mb-3 px-1 text-[13px] font-semibold text-fg-muted">Danger Zone</h3>
      <div className="flex items-center gap-6 rounded-[18px] bg-surface-2/60 p-6">
        <div className="min-w-0 flex-1">
          <p className="text-[15px] font-semibold">Delete this project</p>
          <p className="mt-1 text-[13px] leading-relaxed text-fg-muted">
            Stops every service in every environment and removes the project. Each running database gets a final
            backup first; if a backup fails, nothing is deleted.
          </p>
        </div>
        <Button variant="danger" className="shrink-0" onClick={() => setOpen(true)}>
          Delete Project
        </Button>
      </div>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`Delete ${project.name}?`}
        description="Running databases are backed up first. This cannot be undone from the dashboard."
        confirmLabel="Delete project"
        confirmText={project.name}
        danger
        loading={del.isPending}
        onConfirm={() => del.mutate()}
      />
    </section>
  )
}
