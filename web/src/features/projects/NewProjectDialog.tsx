import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Textarea } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'

export function NewProjectDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const qc = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: api.createProject,
    onSuccess: ({ project, environment }) => {
      void qc.invalidateQueries({ queryKey: keys.projects })
      onOpenChange(false)
      setName('')
      setDescription('')
      void navigate({ to: '/projects/$projectId', params: { projectId: project.id }, search: { env: environment.id } })
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="New project" description="A production environment is created automatically.">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate({ name: name.trim(), description: description.trim() })
          }}
        >
          <Field label="Name" htmlFor="project-name">
            <Input
              id="project-name"
              autoFocus
              required
              maxLength={80}
              placeholder="my-app"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field label="Description" htmlFor="project-description" hint="Optional.">
            <Textarea id="project-description" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
          </Field>
          <DialogFooter>
            <Button variant="ghost" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
              Create project
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}
