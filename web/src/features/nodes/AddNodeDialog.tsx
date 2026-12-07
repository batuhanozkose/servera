import { useMutation, useQueryClient } from '@tanstack/react-query'
import { TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { NodeJoin } from '@/lib/types'

export function AddNodeDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Add a node" description="Join another server to this installation." size="xl">
        {/* Mounted only while open, so the one-time token is forgotten when the dialog closes. */}
        <AddNodeForm onDone={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function AddNodeForm({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('')
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api.createNode(name.trim()),
    meta: { silent: true },
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.nodes }),
  })

  if (create.data) {
    return (
      <>
        <JoinCommand join={create.data} />
        <DialogFooter>
          <Button variant="primary" onClick={onDone}>
            Done
          </Button>
        </DialogFooter>
      </>
    )
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field label="Node name" htmlFor="node-name" hint="Lowercase letters, digits and dashes work best, e.g. worker-2.">
        <Input id="node-name" required maxLength={63} spellCheck={false} placeholder="worker-2" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Requirements />
      {create.error && <ErrorState message={errorMessage(create.error)} />}
      <DialogFooter>
        <Button variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create join command
        </Button>
      </DialogFooter>
    </form>
  )
}

function Requirements() {
  return (
    <div className="rounded-lg border border-border bg-surface-2 px-3 py-2.5 text-[13px]">
      <p className="font-medium">Server requirements</p>
      <ul className="mt-1 list-disc pl-5 text-fg-muted">
        <li>Ubuntu 24.04 or 26.04, fresh install, root or sudo access</li>
        <li>UDP 51820 open between all nodes (WireGuard mesh)</li>
        <li>TCP 80 and 443 open to the internet (every node can serve domains)</li>
      </ul>
    </div>
  )
}

export function JoinCommand({ join }: { join: NodeJoin }) {
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-start gap-2 rounded-lg border border-warning/40 bg-warning-soft px-3 py-2.5 text-[13px] text-warning">
        <TriangleAlert className="mt-0.5 size-4 shrink-0" />
        <p>
          The token in this command is shown only once. Copy it now and run it on <span className="font-medium">{join.node.name}</span>{' '}
          as root. It lets that server join as this node.
        </p>
      </div>
      <div className="flex items-start gap-2 rounded-lg border border-border bg-log-bg p-3">
        <code className="min-w-0 flex-1 font-mono text-[12px] leading-relaxed break-all whitespace-pre-wrap select-all">
          {join.joinCommand}
        </code>
        <CopyButton value={join.joinCommand} label="Copy join command" />
      </div>
      <Requirements />
      <p className="text-xs text-fg-muted">The node shows as online on this page once the agent connects.</p>
    </div>
  )
}
