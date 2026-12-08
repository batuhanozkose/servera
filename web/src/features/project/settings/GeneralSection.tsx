import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { DoneButton } from '@/components/ui/DoneButton'
import { CopyField } from '@/components/ui/CopyField'
import { Field, Input, Textarea } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Project } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

export function GeneralSection({ project }: { project: Project }) {
  const [name, setName] = useState(project.name)
  const [description, setDescription] = useState(project.description)
  const qc = useQueryClient()
  const [saved, flashSaved] = useFlash()
  const save = useMutation({
    mutationFn: () => api.updateProject(project.id, { name: name.trim(), description }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.project(project.id) })
      void qc.invalidateQueries({ queryKey: keys.projects })
      flashSaved()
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
            <CopyField id="ps-id" value={project.id} label="Copy project ID" />
          </Field>
        </div>
        <div className="flex justify-end">
          <DoneButton type="submit" variant="primary" disabled={!saved && (!dirty || !name.trim())} loading={save.isPending} done={saved} doneLabel="Saved">
            Save Changes
          </DoneButton>
        </div>
      </form>
    </>
  )
}
