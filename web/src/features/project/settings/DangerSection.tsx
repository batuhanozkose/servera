import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { toast } from 'sonner'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { api, errorMessage, isApiError } from '@/lib/api'
import { keys, useCanvas } from '@/lib/queries'
import type { CanvasService, Project } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

/** What cannot be undone: removing services one by one, or the whole project. */
export function DangerSection({ project, environmentId }: { project: Project; environmentId: string }) {
  const canvas = useCanvas(project.id, environmentId)
  const [removing, setRemoving] = useState<CanvasService | null>(null)
  const [deleting, setDeleting] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const removeService = useMutation({
    mutationFn: (s: CanvasService) => api.deleteService(s.service.id, s.service.name),
    onSuccess: (_d, s) => {
      setRemoving(null)
      void qc.invalidateQueries({ queryKey: ['canvas', project.id] })
      void qc.invalidateQueries({ queryKey: keys.projects })
      toast.success(`${s.service.name} removed`)
    },
  })
  // When a database cannot be backed up first (it crashes on start, say), deleting stops and says
  // why; the person can then delete without that backup, knowingly.
  const [backupFailed, setBackupFailed] = useState<string | null>(null)
  const deleteProject = useMutation({
    mutationFn: (skipFinalBackup: boolean) => api.deleteProject(project.id, project.name, skipFinalBackup),
    meta: { silent: true },
    onError: (err) => {
      if (isApiError(err) && err.status === 409 && err.message.startsWith('final backup failed')) {
        setBackupFailed(err.message.replace(/^final backup failed, nothing was deleted: /, ''))
      }
    },
    onSuccess: () => {
      setDeleting(false)
      setBackupFailed(null)
      void qc.invalidateQueries({ queryKey: keys.projects })
      toast.success(`${project.name} deleted`)
      void navigate({ to: '/' })
    },
  })
  const services = canvas.data?.services ?? []

  return (
    <>
      <SectionHeader title="Danger Zone" />
      <h2 className="mb-3 flex items-center gap-2 px-1 text-[15px] font-semibold">Services</h2>
      <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
        {services.map((s) => (
          <li key={s.service.id} className="flex min-h-[60px] items-center gap-3.5 px-5">
            <ServiceIcon service={s.service} source={s.config.source} />
            <span className="min-w-0 flex-1 truncate text-[14.5px] font-medium">{s.service.name}</span>
            <Button variant="destructive" size="sm" onClick={() => setRemoving(s)}>
              Remove
            </Button>
          </li>
        ))}
        {services.length === 0 && <li className="px-5 py-6 text-center text-[13px] text-fg-muted">No services</li>}
      </ul>

      <h2 className="mt-10 mb-3 px-1 text-[15px] font-semibold">Project</h2>
      <div className="flex items-center gap-6 rounded-[18px] bg-danger-soft/30 p-5 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--danger)_25%,transparent)]">
        <p className="min-w-0 flex-1 text-[14px]">
          Delete <span className="font-semibold">{project.name}</span> with every service and its data in every environment.
        </p>
        <Button variant="destructive" onClick={() => setDeleting(true)}>
          Delete Project
        </Button>
      </div>

      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={`Remove ${removing?.service.name}?`}
        description={
          removing?.service.kind === 'database'
            ? 'It stops in every environment and is removed; a final backup is taken first.'
            : 'It stops in every environment and is removed with its deployments and variables.'
        }
        confirmLabel="Remove Service"
        confirmText={removing?.service.name}
        danger
        loading={removeService.isPending}
        onConfirm={() => removing && removeService.mutate(removing)}
      />
      <ConfirmDialog
        open={deleting}
        onOpenChange={(o) => {
          setDeleting(o)
          if (!o) {
            setBackupFailed(null)
            deleteProject.reset()
          }
        }}
        title={`Delete ${project.name}?`}
        description={
          backupFailed
            ? 'A database could not be backed up first, so nothing was deleted. You can delete the project without that final backup; earlier backups are kept.'
            : 'Running databases are backed up first. This cannot be undone from the dashboard.'
        }
        confirmLabel={backupFailed ? 'Delete Without Backup' : 'Delete Project'}
        confirmText={project.name}
        danger
        loading={deleteProject.isPending}
        onConfirm={() => deleteProject.mutate(backupFailed !== null)}
      >
        {backupFailed && (
          <p className="rounded-[10px] bg-danger-soft/40 p-3 text-left text-[12.5px] [overflow-wrap:anywhere] text-danger" role="alert">
            {backupFailed}
          </p>
        )}
        {deleteProject.error && !backupFailed && (
          <p className="text-[12.5px] text-danger" role="alert">
            {errorMessage(deleteProject.error)}
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}
