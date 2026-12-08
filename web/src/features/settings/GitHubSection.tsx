import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Plus, Webhook } from 'lucide-react'
import { GitHubMark as Github } from '@/components/ServiceIcon'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'

const queryKey = ['settings', 'github'] as const

/** Submits the app manifest to GitHub with a real form POST (GitHub's manifest flow). */
function postManifest(url: string, manifest: Record<string, unknown>) {
  const form = document.createElement('form')
  form.method = 'POST'
  form.action = url
  const input = document.createElement('input')
  input.type = 'hidden'
  input.name = 'manifest'
  input.value = JSON.stringify(manifest)
  form.appendChild(input)
  document.body.appendChild(form)
  form.submit()
}

export function GitHubSection() {
  const qc = useQueryClient()
  const status = useQuery({ queryKey, queryFn: api.github })
  const [org, setOrg] = useState('')
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)

  // Feedback after returning from GitHub (?github=installed|error|invalid-state).
  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const result = params.get('github')
    if (!result) return
    if (result === 'installed') toast.success('GitHub App installed')
    else if (result === 'error') toast.error('GitHub did not complete the app creation. Try again.')
    else if (result === 'invalid-state') toast.error('The GitHub link expired. Start again from this page.')
    params.delete('github')
    const q = params.toString()
    window.history.replaceState(null, '', window.location.pathname + (q ? `?${q}` : '') + window.location.hash)
  }, [])

  const create = useMutation({
    // GitHub sends the browser back to where this started: a welcome step or Settings.
    mutationFn: () =>
      api.githubManifest(org.trim() || undefined, window.location.pathname.startsWith('/welcome') ? 'welcome' : 'settings'),
    meta: { silent: true },
    onSuccess: (m) => postManifest(m.url, m.manifest),
    onError: (err) => toast.error(errorMessage(err)),
  })
  const disconnect = useMutation({
    mutationFn: api.githubDisconnect,
    onSuccess: () => {
      setConfirmDisconnect(false)
      toast.success('GitHub App disconnected from Servera')
      void qc.invalidateQueries({ queryKey })
    },
  })

  return (
    <section aria-labelledby="settings-github-title" className="flex flex-col gap-4">
      <div>
        <h2 id="settings-github-title" className="text-[16px] font-semibold tracking-tight">
          GitHub
        </h2>
        <p className="mt-1 text-[13px] text-fg-muted">
          A private GitHub App owned by you gives Servera read access to the repositories you choose, deploys on push
          and shows deployment results next to each commit.
        </p>
      </div>

      {status.isPending ? (
        <SkeletonRows rows={2} />
      ) : status.isError ? (
        <ErrorState message={errorMessage(status.error)} onRetry={() => void status.refetch()} />
      ) : !status.data.configured ? (
        <div className="flex flex-col gap-4 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]">
          <div className="flex items-start gap-3">
            <span className="flex size-9 shrink-0 items-center justify-center rounded-[12px] bg-surface-2">
              <Github className="size-4" />
            </span>
            <div className="min-w-0 flex-1 text-[13px] text-fg-muted">
              <h3 className="text-[14px] font-semibold text-fg">Create a GitHub App</h3>
              <p className="mt-0.5">
                You will confirm the app on GitHub, then choose which repositories it can read. Its credentials come back
                to Servera automatically and are stored encrypted.
              </p>
              {!status.data.webhooks && (
                <p className="mt-2 flex items-start gap-1.5 text-xs text-warning">
                  <Webhook className="mt-0.5 size-3.5 shrink-0" />
                  {status.data.publicUrl} is not reachable from the internet, so the app is created without webhooks.
                  New commits are still picked up within 30 seconds by polling; webhooks turn on when Servera runs on a
                  public HTTPS domain.
                </p>
              )}
            </div>
          </div>
          <div className="flex items-end gap-3">
            <Field label="Organization (optional)" htmlFor="gh-org" hint="Leave empty to create the app on your personal account." className="flex-1">
              <Input id="gh-org" value={org} onChange={(e) => setOrg(e.target.value)} placeholder="my-company" />
            </Field>
            <Button variant="primary" icon={<Github className="size-4" />} loading={create.isPending} onClick={() => create.mutate()}>
              Create GitHub App
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-4 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]">
          <div className="flex items-start gap-3">
            <span className="flex size-9 shrink-0 items-center justify-center rounded-[12px] bg-surface-2">
              <Github className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <h3 className="truncate text-[14px] font-semibold">{status.data.app?.name}</h3>
                <Badge tone="success">Connected</Badge>
                <Badge tone={status.data.webhooks ? 'info' : 'neutral'}>{status.data.webhooks ? 'Webhooks' : 'Polling'}</Badge>
              </div>
              <p className="mt-0.5 text-[13px] text-fg-muted">Owned by {status.data.app?.owner}</p>
            </div>
            <a href={status.data.app?.htmlUrl} target="_blank" rel="noreferrer" className="text-xs text-fg-muted hover:text-fg">
              <span className="inline-flex items-center gap-1">
                App settings <ExternalLink className="size-3" />
              </span>
            </a>
          </div>
          {status.data.error && <p className="text-xs text-danger">{status.data.error}</p>}
          <div className="flex flex-col gap-2">
            <h4 className="text-xs font-medium text-fg-muted">Installed on</h4>
            {(status.data.installations ?? []).length === 0 ? (
              <p className="rounded-lg border border-dashed border-border px-3 py-4 text-center text-[13px] text-fg-muted">
                Not installed on any account yet. Install it to give Servera access to repositories.
              </p>
            ) : (
              <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/50 shadow-[inset_0_0_0_1px_var(--border)]">
                {status.data.installations?.map((i) => (
                  <li key={i.id} className="flex items-center gap-3 px-3 py-2 text-[13px]">
                    <span className="flex-1 font-medium">{i.account}</span>
                    <span className="text-xs text-fg-muted">
                      {i.repositorySelection === 'all' ? 'All repositories' : 'Selected repositories'}
                    </span>
                    <a href={i.htmlUrl} target="_blank" rel="noreferrer" className="text-xs text-fg-muted hover:text-fg">
                      Configure
                    </a>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div className="flex items-center justify-between gap-3">
            <a href={status.data.installUrl} className="inline-flex">
              <Button size="sm" icon={<Plus className="size-4" />}>
                Install on Another Account
              </Button>
            </a>
            <Button size="sm" variant="ghost" onClick={() => setConfirmDisconnect(true)}>
              Disconnect
            </Button>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect the GitHub App?"
        description="Servera forgets the app's credentials. Private repositories can no longer be built until you connect an app again. The app itself stays on GitHub; delete it there if you no longer need it."
        confirmLabel="Disconnect"
        danger
        loading={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </section>
  )
}
