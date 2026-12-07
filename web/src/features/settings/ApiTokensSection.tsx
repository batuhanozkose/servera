import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { useProjects } from '@/lib/queries'

/** The signed-in user's API tokens: create (optionally scoped) and revoke. */
export function ApiTokensSection() {
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: api.tokens })
  const projects = useProjects()
  const [adding, setAdding] = useState(false)
  const [name, setName] = useState('')
  const [role, setRole] = useState('')
  const [scope, setScope] = useState<string[]>([])
  const [days, setDays] = useState('0')
  const [created, setCreated] = useState<string | null>(null)
  const [toRevoke, setToRevoke] = useState<string | null>(null)
  const projectName = (id: string) => projects.data?.find((p) => p.id === id)?.name ?? id.slice(0, 8)

  const create = useMutation({
    mutationFn: () => api.createToken({ name: name.trim(), role, projects: scope, expiresInDays: Number(days) || 0 }),
    onSuccess: (r) => {
      setCreated(r.token)
      setAdding(false)
      setName('')
      setRole('')
      setScope([])
      void qc.invalidateQueries({ queryKey: ['tokens'] })
    },
  })
  const revoke = useMutation({
    mutationFn: api.deleteToken,
    onSuccess: () => {
      setToRevoke(null)
      toast.success('Token revoked')
      void qc.invalidateQueries({ queryKey: ['tokens'] })
    },
  })

  return (
    <section aria-labelledby="settings-tokens-title" className="flex flex-col gap-4">
      <div>
        <h2 id="settings-tokens-title" className="text-[16px] font-semibold tracking-tight">
          API tokens
        </h2>
        <p className="mt-1 text-[13px] text-fg-muted">
          For CI, scripts and AI agents (<code>SERVERA_TOKEN</code>). A token acts as you; limit it to some projects and a
          lower role where you can. Tokens created by <code>servera login</code> appear here too.
        </p>
      </div>
      {tokens.isPending ? (
        <SkeletonRows rows={2} />
      ) : tokens.isError ? (
        <ErrorState message={errorMessage(tokens.error)} />
      ) : (
        tokens.data.length > 0 && (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {tokens.data.map((t) => (
              <li key={t.id} className="flex items-center gap-3 px-3 py-2.5 text-[13px]">
                <KeyRound className="size-3.5 shrink-0 text-fg-muted" aria-hidden />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium">{t.name}</div>
                  <div className="text-xs text-fg-subtle">
                    <code>{t.prefix}…</code> ·{' '}
                    {t.projects ? t.projects.map(projectName).join(', ') : 'all projects'} · {t.role ?? 'your role'} · last used{' '}
                    {t.lastUsedAt ? relativeTime(t.lastUsedAt) : 'never'}
                    {t.expiresAt && ` · expires ${new Date(t.expiresAt).toLocaleDateString()}`}
                  </div>
                </div>
                <IconButton size="sm" label={`Revoke ${t.name}`} onClick={() => setToRevoke(t.id)}>
                  <Trash2 className="size-3.5" />
                </IconButton>
              </li>
            ))}
          </ul>
        )
      )}
      {created && (
        <div className="rounded-lg border border-warning/40 bg-warning-soft p-3 text-[13px]">
          <p className="font-medium">New token (shown once)</p>
          <div className="mt-1 flex items-center gap-2">
            <code className="truncate">{created}</code>
            <CopyButton value={created} label="Copy token" />
          </div>
        </div>
      )}
      {adding ? (
        <form
          className="flex flex-col gap-3 rounded-lg border border-border p-3"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          <div className="grid grid-cols-[1fr_160px_140px] gap-3">
            <Field label="Name" htmlFor="tok-name">
              <Input id="tok-name" autoFocus required placeholder="GitHub Actions" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label="Role ceiling" htmlFor="tok-role">
              <Select id="tok-role" value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="">Your role</option>
                <option value="admin">Admin</option>
                <option value="member">Member (deploy)</option>
                <option value="viewer">Viewer (read-only)</option>
              </Select>
            </Field>
            <Field label="Expires" htmlFor="tok-exp">
              <Select id="tok-exp" value={days} onChange={(e) => setDays(e.target.value)}>
                <option value="0">Never</option>
                <option value="30">in 30 days</option>
                <option value="90">in 90 days</option>
                <option value="365">in 1 year</option>
              </Select>
            </Field>
          </div>
          <fieldset className="flex flex-wrap gap-x-4 gap-y-1.5">
            <legend className="mb-1 text-xs text-fg-muted">Projects (none selected: all, including future projects)</legend>
            {projects.data?.map((p) => (
              <label key={p.id} className="flex items-center gap-1.5 text-[13px]">
                <input
                  type="checkbox"
                  checked={scope.includes(p.id)}
                  onChange={(ev) => setScope(ev.target.checked ? [...scope, p.id] : scope.filter((x) => x !== p.id))}
                />
                {p.name}
              </label>
            ))}
          </fieldset>
          {create.error && <ErrorState message={errorMessage(create.error)} />}
          <div className="flex justify-end gap-2">
            <Button size="sm" variant="ghost" onClick={() => setAdding(false)}>
              Cancel
            </Button>
            <Button size="sm" type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
              Create token
            </Button>
          </div>
        </form>
      ) : (
        <div>
          <Button icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            Create token
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={toRevoke !== null}
        onOpenChange={(o) => !o && setToRevoke(null)}
        title="Revoke this token?"
        description="Anything using it (CI, scripts, a CLI login, an AI agent) stops working immediately."
        confirmLabel="Revoke token"
        danger
        loading={revoke.isPending}
        onConfirm={() => toRevoke && revoke.mutate(toRevoke)}
      />
    </section>
  )
}
