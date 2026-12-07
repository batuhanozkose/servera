import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown, Layers, Plus } from 'lucide-react'
import { useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Environment } from '@/lib/types'

export function EnvironmentSwitcher({
  projectId,
  environments,
  current,
  onSelect,
}: {
  projectId: string
  environments: Environment[]
  current: Environment
  onSelect: (id: string) => void
}) {
  const [creating, setCreating] = useState(false)
  const openingDialog = useRef(false)
  return (
    <>
      <MenuRoot>
        <MenuTrigger
          aria-label={`Environment: ${current.name}. Switch environment`}
          className="inline-flex h-7 items-center gap-1.5 rounded-md px-2 text-[13px] text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2"
        >
          <Layers className="size-3.5" />
          <span className="max-w-40 truncate">{current.name}</span>
          <ChevronDown className="size-3.5" />
        </MenuTrigger>
        <MenuContent
          align="start"
          className="min-w-56"
          onCloseAutoFocus={(e) => {
            // Let the dialog keep focus instead of returning it to the menu trigger.
            if (openingDialog.current) e.preventDefault()
            openingDialog.current = false
          }}
        >
          <MenuLabel>Environments</MenuLabel>
          {environments.map((e) => (
            <MenuItem key={e.id} onSelect={() => onSelect(e.id)}>
              <span className="flex-1 truncate">{e.name}</span>
              {e.id === current.id && <Check className="size-3.5 text-accent-text" />}
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem
            icon={<Plus />}
            onSelect={() => {
              openingDialog.current = true
              setCreating(true)
            }}
          >
            New environment
          </MenuItem>
        </MenuContent>
      </MenuRoot>
      <NewEnvironmentDialog
        open={creating}
        onOpenChange={setCreating}
        projectId={projectId}
        environments={environments}
        defaultFrom={current.id}
        onCreated={onSelect}
      />
    </>
  )
}

function NewEnvironmentDialog({
  open,
  onOpenChange,
  ...form
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  projectId: string
  environments: Environment[]
  defaultFrom: string
  onCreated: (id: string) => void
}) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent
        title="New environment"
        description="Environments are isolated copies of your services with their own variables, domains and deployments."
      >
        {/* Mounted only while open, so its state starts fresh every time. */}
        <NewEnvironmentForm {...form} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function NewEnvironmentForm({
  projectId,
  environments,
  defaultFrom,
  onCreated,
  onDone,
}: {
  projectId: string
  environments: Environment[]
  defaultFrom: string
  onCreated: (id: string) => void
  onDone: () => void
}) {
  const [name, setName] = useState('')
  const [from, setFrom] = useState(defaultFrom)
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api.createEnvironment(projectId, { name: name.trim(), from: from || undefined }),
    onSuccess: (env) => {
      void qc.invalidateQueries({ queryKey: keys.project(projectId) })
      onDone()
      onCreated(env.id)
    },
  })
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field label="Name" htmlFor="env-name">
        <Input id="env-name" autoFocus required placeholder="staging" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field
        label="Copy from"
        htmlFor="env-from"
        hint={
          from
            ? 'Copies service configuration, variables and volumes. Domains and deployments are not copied.'
            : 'Services appear in an empty environment but have no configuration there yet.'
        }
      >
        <Select id="env-from" value={from} onChange={(e) => setFrom(e.target.value)}>
          <option value="">Empty environment</option>
          {environments.map((e) => (
            <option key={e.id} value={e.id}>
              {e.name}
            </option>
          ))}
        </Select>
      </Field>
      <DialogFooter>
        <Button variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create environment
        </Button>
      </DialogFooter>
    </form>
  )
}
