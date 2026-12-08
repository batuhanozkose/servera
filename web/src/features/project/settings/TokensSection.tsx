import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Trash2 } from 'lucide-react'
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
import type { APIToken } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

const ACCESS = [
  { role: 'viewer', label: 'Read only', note: 'See services, logs and metrics (not variables)' },
  { role: 'member', label: 'Deploy', note: 'Also deploy, change variables and settings' },
  { role: 'admin', label: 'Full', note: 'Also manage domains, webhooks and delete services' },
]

/**
 * Tokens for this project only: for CI, scripts and AI agents (the CLI and its MCP server read
 * SERVERA_TOKEN). A token can never reach another project, and its access is capped by the role
 * chosen here.
 */
export function TokensSection({ projectId }: { projectId: string }) {
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: api.tokens })
  const [name, setName] = useState('')
  const [role, setRole] = useState('member')
  const [days, setDays] = useState('90')
  const [created, setCreated] = useState<{ name: string; token: string } | null>(null)
  const [revoking, setRevoking] = useState<APIToken | null>(null)
  const mine = (tokens.data ?? []).filter((t) => t.projects?.length === 1 && t.projects[0] === projectId)

  const create = useMutation({
    mutationFn: () => api.createToken({ name: name.trim(), role, projects: [projectId], expiresInDays: Number(days) }),
    onSuccess: (res) => {
      setCreated({ name: name.trim(), token: res.token })
      setName('')
      void qc.invalidateQueries({ queryKey: ['tokens'] })
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const revoke = useMutation({
    mutationFn: (t: APIToken) => api.deleteToken(t.id),
    onSuccess: () => {
      setRevoking(null)
      void qc.invalidateQueries({ queryKey: ['tokens'] })
      toast.success('Token revoked')
    },
  })

  return (
    <>
      <SectionHeader
        title="Tokens"
        info="Tokens that act on this project only, for CI, scripts and AI agents. Use one as SERVERA_TOKEN with the servera CLI or its MCP server. The token is shown once."
      />
      <form
        className="flex items-end gap-3 rounded-[18px] bg-surface-2/60 p-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) create.mutate()
        }}
      >
        <Field label="Name" htmlFor="tk-name" className="min-w-0 flex-1">
          <Input id="tk-name" placeholder="GitHub Actions, Claude…" maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Access" htmlFor="tk-role" className="w-40">
          <Select id="tk-role" value={role} onChange={(e) => setRole(e.target.value)} title={ACCESS.find((a) => a.role === role)?.note}>
            {ACCESS.map((a) => (
              <option key={a.role} value={a.role}>
                {a.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Expires" htmlFor="tk-exp" className="w-36">
          <Select id="tk-exp" value={days} onChange={(e) => setDays(e.target.value)}>
            <option value="30">In 30 days</option>
            <option value="90">In 90 days</option>
            <option value="365">In a year</option>
            <option value="0">Never</option>
          </Select>
        </Field>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create
        </Button>
      </form>

      {created && (
        <div className="mt-4 rounded-[18px] bg-success-soft p-5" role="status">
          <p className="text-[14px] font-semibold">{created.name} is ready. Copy it now; it is not shown again.</p>
          <div className="mt-3 flex gap-2">
            <Input readOnly value={created.token} className="font-mono" onFocus={(e) => e.currentTarget.select()} />
            <CopyButton value={created.token} label="Copy token" />
          </div>
          <pre className="mt-3 overflow-x-auto rounded-[10px] bg-surface/70 px-3 py-2 font-mono text-[12px] text-fg-muted">
            {`export SERVERA_TOKEN=${created.token.slice(0, 12)}…\nservera status`}
          </pre>
        </div>
      )}

      <h2 className="mt-10 mb-3 px-1 text-[15px] font-semibold">This project’s tokens</h2>
      {tokens.isPending ? (
        <SkeletonRows rows={2} />
      ) : tokens.isError ? (
        <ErrorState message={errorMessage(tokens.error)} />
      ) : mine.length === 0 ? (
        <div className="flex flex-col items-center rounded-[18px] border border-dashed border-border-strong px-6 py-10 text-center">
          <KeyRound className="size-5 text-fg-subtle" />
          <p className="mt-2 text-[13.5px] text-fg-muted">No tokens yet</p>
        </div>
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
          {mine.map((t) => (
            <li key={t.id} className="flex min-h-[60px] items-center gap-4 px-5">
              <div className="min-w-0 flex-1">
                <p className="text-[14px] font-medium">{t.name}</p>
                <p className="mt-0.5 font-mono text-[12px] text-fg-subtle">{t.prefix}…</p>
              </div>
              <span className="w-24 text-[12.5px] text-fg-muted">{ACCESS.find((a) => a.role === t.role)?.label ?? 'Full'}</span>
              <span className="w-32 text-[12.5px] text-fg-muted">{t.lastUsedAt ? `Used ${relativeTime(t.lastUsedAt)}` : 'Never used'}</span>
              <span className="w-28 text-[12.5px] text-fg-muted">{t.expiresAt ? `Expires ${relativeTime(t.expiresAt)}` : 'No expiry'}</span>
              <IconButton label={`Revoke ${t.name}`} onClick={() => setRevoking(t)}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}

      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(o) => !o && setRevoking(null)}
        title={`Revoke ${revoking?.name}?`}
        description="Anything using it stops working at once."
        confirmLabel="Revoke Token"
        danger
        loading={revoke.isPending}
        onConfirm={() => revoking && revoke.mutate(revoking)}
      />
    </>
  )
}
