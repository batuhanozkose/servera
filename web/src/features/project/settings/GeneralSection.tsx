import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { Field, Input, Textarea } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Project } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

export function GeneralSection({ project }: { project: Project }) {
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
    <>
      <SectionHeader title="General" />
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
            <div className="flex gap-2">
              <Input id="ps-id" readOnly value={project.id} className="font-mono text-fg-muted" />
              <CopyButton value={project.id} label="Copy project ID" />
            </div>
          </Field>
        </div>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" disabled={!dirty || !name.trim()} loading={save.isPending}>
            Save Changes
          </Button>
        </div>
      </form>
    </>
  )
}
