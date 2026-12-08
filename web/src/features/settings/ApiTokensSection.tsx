import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { withViewTransition } from '@/lib/motion'
import { useProjects } from '@/lib/queries'
import { ProjectAccess } from './ProjectAccess'
import type { APIToken } from '@/lib/types'

/** The signed-in user's API tokens: create (optionally scoped) and revoke. */
export function ApiTokensSection() {
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: api.tokens })
  const projects = useProjects()
  const [adding, setAdding] = useState(false)
  const [name, setName] = useState('')
  const [role, setRole] = useState('')
  const [scope, setScope] = useState<string[]>([])
  const [onlySome, setOnlySome] = useState(false)
  const [days, setDays] = useState('0')
  const [created, setCreated] = useState<string | null>(null)
  const [toRevoke, setToRevoke] = useState<string | null>(null)
  const projectName = (id: string) => projects.data?.find((p) => p.id === id)?.name ?? id.slice(0, 8)
  // `servera login` makes an unrestricted token per machine, named "CLI on <host>": many of them
  // are sign-ins, not tokens someone made on purpose, so they fold away under their own heading.
  const isLogin = (t: APIToken) => /^CLI on /.test(t.name) && !t.role && !t.projects
  const made = (tokens.data ?? []).filter((t) => !isLogin(t))
  const logins = (tokens.data ?? []).filter(isLogin)

  const create = useMutation({
    mutationFn: () => api.createToken({ name: name.trim(), role, projects: scope, expiresInDays: Number(days) || 0 }),
    onSuccess: (r) => {
      setCreated(r.token)
      setAdding(false)
      setName('')
      setRole('')
      setScope([])
      setOnlySome(false)
      void qc.invalidateQueries({ queryKey: ['tokens'] })
    },
  })
  const revoke = useMutation({
    mutationFn: api.deleteToken,
    onSuccess: (_r, id) => {
      setToRevoke(null)
      // The row leaves in place before the list is fetched again.
      withViewTransition(() => qc.setQueryData<APIToken[]>(['tokens'], (list) => list?.filter((t) => t.id !== id)))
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
          <div className="flex flex-col gap-3">
            {made.length > 0 && <TokenList tokens={made} projectName={projectName} onRevoke={setToRevoke} />}
            {logins.length > 0 && (
              <details className="group">
                <summary className="flex h-9 cursor-pointer list-none items-center gap-2 rounded-[10px] px-2 text-[13px] text-fg-muted hover:text-fg [&::-webkit-details-marker]:hidden">
                  <ChevronRight className="size-4 transition-transform group-open:rotate-90" />
                  {logins.length} {logins.length === 1 ? 'sign-in' : 'sign-ins'} from <code className="font-mono text-[12px]">servera login</code>
                </summary>
                <div className="mt-2">
                  <TokenList tokens={logins} projectName={projectName} onRevoke={setToRevoke} />
                </div>
              </details>
            )}
          </div>
        )
      )}
      {created && (
        <div className="flex flex-col gap-3 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)] animate-expand" role="status">
          <div className="flex items-center gap-3">
            <span className="flex size-8 items-center justify-center rounded-full bg-success text-white animate-pop">
              <DrawnCheck className="size-4" />
            </span>
            <div>
              <p className="text-[14px] font-semibold">Token created</p>
              <p className="text-[12.5px] text-fg-muted">Shown only now. Copy it into your CI secrets or agent config.</p>
            </div>
          </div>
          <CopyField value={created} label="Copy token" />
        </div>
      )}
      {adding ? (
        <form
          className="flex flex-col gap-5 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)] animate-expand"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          <h3 className="text-[14px] font-semibold">New token</h3>
          <div className="grid grid-cols-[1fr_180px_150px] gap-3">
            <Field label="Name" htmlFor="tok-name">
              <Input id="tok-name" autoFocus required placeholder="GitHub Actions" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label="Access" htmlFor="tok-role">
              <Select id="tok-role" value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="">Same as yours</option>
                <option value="admin">Full</option>
                <option value="member">Deploy</option>
                <option value="viewer">Read only</option>
              </Select>
            </Field>
            <Field label="Expires" htmlFor="tok-exp">
              <Select id="tok-exp" value={days} onChange={(e) => setDays(e.target.value)}>
                <option value="0">Never</option>
                <option value="30">In 30 days</option>
                <option value="90">In 90 days</option>
                <option value="365">In a year</option>
              </Select>
            </Field>
          </div>
          <ProjectAccess projects={projects.data ?? []} value={scope} onChange={setScope} only={onlySome} onOnlyChange={setOnlySome} />
          {create.error && <ErrorState message={errorMessage(create.error)} />}
          <div className="flex items-center justify-end gap-2 border-t border-border pt-4">
            <span className="mr-auto text-[12.5px] text-fg-muted">
              {onlySome
                ? scope.length
                  ? `Reaches ${scope.length} ${scope.length === 1 ? 'project' : 'projects'}`
                  : 'Choose at least one project'
                : 'Reaches every project, including new ones'}
            </span>
            <Button variant="ghost" onClick={() => setAdding(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim() || (onlySome && scope.length === 0)}>
              Create Token
            </Button>
          </div>
        </form>
      ) : (
        <div>
          <Button icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            Create Token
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

function TokenList({
  tokens,
  projectName,
  onRevoke,
}: {
  tokens: APIToken[]
  projectName: (id: string) => string
  onRevoke: (id: string) => void
}) {
  return (
    <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/50 shadow-[inset_0_0_0_1px_var(--border)]">
      {tokens.map((t) => (
        <li key={t.id} style={{ viewTransitionName: `token-${t.id}` }} className="group flex items-center gap-3.5 px-4 py-3 text-[13px]">
          <KeyRound className="size-4 shrink-0 text-fg-subtle" aria-hidden />
          <div className="min-w-0 flex-1">
            <div className="truncate text-[14px] font-medium">{t.name}</div>
            <div className="mt-0.5 truncate text-[12px] text-fg-muted">
              <code className="font-mono">{t.prefix}…</code> · {t.projects ? t.projects.map(projectName).join(', ') : 'all projects'} ·{' '}
              {t.role ?? 'your role'}
            </div>
          </div>
          <span className="w-32 text-right text-[12px] text-fg-subtle">{t.lastUsedAt ? `Used ${relativeTime(t.lastUsedAt)}` : 'Never used'}</span>
          <IconButton size="sm" label={`Revoke ${t.name}`} onClick={() => onRevoke(t.id)} className="opacity-60 group-hover:opacity-100">
            <Trash2 className="size-3.5" />
          </IconButton>
        </li>
      ))}
    </ul>
  )
}
