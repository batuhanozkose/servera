import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ArrowRight, ExternalLink, GitBranch, GitPullRequest, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Select, Switch } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Environment, PreviewSettings, ProjectPreviews, PullRequestPreview } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

const LIMITS = [1, 2, 3, 5, 10, 20]

/** Pull request previews (ADR 0041): an environment per open pull request, deleted when it closes. */
export function PreviewsSection({ projectId, environments }: { projectId: string; environments: Environment[] }) {
  const qc = useQueryClient()
  const key = ['project', projectId, 'previews'] as const
  const data = useQuery({ queryKey: key, queryFn: () => api.previews(projectId), refetchInterval: 15_000 })
  const done = (d: ProjectPreviews) => {
    qc.setQueryData(key, d)
    void qc.invalidateQueries({ queryKey: keys.project(projectId) })
  }
  const save = useMutation({
    mutationFn: (s: PreviewSettings) => api.setPreviews(projectId, s),
    onSuccess: done,
    onError: (e) => toast.error(errorMessage(e)),
  })
  const sync = useMutation({
    mutationFn: () => api.syncPreviews(projectId),
    onSuccess: done,
    onError: (e) => toast.error(errorMessage(e)),
  })

  const [turningOff, setTurningOff] = useState(false)
  const d = data.data
  // What was chosen shows at once; the server's answer follows.
  const settings = save.isPending && save.variables ? save.variables : (d?.settings ?? { enabled: false })
  const bases = environments.filter((e) => !e.preview)
  const change = (patch: Partial<PreviewSettings>) => save.mutate({ ...settings, ...patch })
  const live = d?.previews.filter((p) => p.state === 'active').length ?? 0

  return (
    <>
      <SectionHeader
        title="Pull Request Previews"
        info="Each open pull request gets an environment of its own, running its branch with empty databases and its own domains. It is deleted when the pull request is closed."
      />
      {!d ? (
        <SkeletonRows rows={3} />
      ) : (
        <div className="flex flex-col gap-6">
          <section className="overflow-hidden rounded-[18px] bg-surface-2/60">
            <div className="flex items-start gap-4 px-5 py-4">
              <div className="min-w-0 flex-1">
                <p className="text-[14.5px] font-medium">Preview every pull request</p>
                <p className="mt-0.5 text-[12.5px] leading-relaxed text-fg-subtle">
                  Pull requests from forks get none: their code would run with a copy of this project's variables.
                </p>
              </div>
              <Switch
                label="Preview every pull request"
                checked={settings.enabled}
                disabled={save.isPending}
                onChange={(on) => (!on && live > 0 ? setTurningOff(true) : change({ enabled: on }))}
              />
            </div>
            {settings.enabled && (
              <div className="grid grid-cols-2 gap-4 border-t border-border px-5 py-4">
                <label className="flex flex-col gap-2">
                  <span className="text-[13px] font-medium">Copy from</span>
                  <Select
                    value={settings.baseEnvironmentId ?? d.base?.id ?? ''}
                    disabled={save.isPending}
                    onChange={(e) => change({ baseEnvironmentId: e.target.value })}
                  >
                    {bases.map((e) => (
                      <option key={e.id} value={e.id}>
                        {e.name}
                      </option>
                    ))}
                  </Select>
                  <span className="text-xs text-fg-subtle">Its settings and variables; never its data.</span>
                </label>
                <label className="flex flex-col gap-2">
                  <span className="text-[13px] font-medium">At most</span>
                  <Select
                    value={String(settings.limit ?? 5)}
                    disabled={save.isPending}
                    onChange={(e) => change({ limit: Number(e.target.value) })}
                  >
                    {LIMITS.map((n) => (
                      <option key={n} value={n}>
                        {n} {n === 1 ? 'preview' : 'previews'} at once
                      </option>
                    ))}
                  </Select>
                  <span className="text-xs text-fg-subtle">Each runs every service of the project.</span>
                </label>
              </div>
            )}
          </section>

          {settings.enabled && <Watching data={d} syncing={sync.isPending} onSync={() => sync.mutate()} />}
          {settings.enabled && <PullRequests projectId={projectId} previews={d.previews} />}
        </div>
      )}
      <ConfirmDialog
        open={turningOff}
        onOpenChange={setTurningOff}
        title="Turn Previews Off?"
        description={`${live === 1 ? 'The open preview is' : `The ${live} open previews are`} deleted with their data. Pull requests get new ones if previews are turned on again.`}
        confirmLabel="Turn Off and Delete"
        danger
        onConfirm={() => {
          setTurningOff(false)
          change({ enabled: false })
        }}
      />
    </>
  )
}

/** Which repositories are watched, and how GitHub's news reaches Servera. */
function Watching({ data, syncing, onSync }: { data: ProjectPreviews; syncing: boolean; onSync: () => void }) {
  const how = data.github.webhooks && data.github.token
    ? 'GitHub tells Servera at once, and Servera looks every minute too.'
    : data.github.token
      ? 'Servera looks every minute: GitHub cannot reach this installation to tell it.'
      : data.github.app
        ? "Servera looks every five minutes: the GitHub App is not installed on this repository's account, and without it GitHub allows 60 requests an hour."
        : 'Servera looks every five minutes: without the GitHub App (Settings → GitHub), GitHub allows 60 requests an hour.'
  return (
    <div className="flex items-start gap-3 px-1">
      <GitBranch className="mt-0.5 size-4 shrink-0 text-fg-muted" aria-hidden />
      <div className="min-w-0 flex-1 text-[13px] leading-relaxed">
        {data.repos.length === 0 ? (
          <p className="text-warning">
            No service in {data.base?.name ?? 'the base environment'} builds from a GitHub repository, so there are no pull
            requests to preview.
          </p>
        ) : (
          <p className="text-fg-muted">
            Watching pull requests to{' '}
            {data.repos.map((r, i) => (
              <span key={r}>
                {i > 0 && ', '}
                <span className="font-medium text-fg">{r}</span>
              </span>
            ))}{' '}
            aimed at the branch {data.base?.name} deploys. {how}
          </p>
        )}
      </div>
      <Button size="sm" icon={<RefreshCw className={syncing ? 'size-3.5 animate-spin' : 'size-3.5'} />} disabled={syncing} onClick={onSync}>
        Check Now
      </Button>
    </div>
  )
}

const STATE: Record<PullRequestPreview['state'], { label: string; tone: 'success' | 'neutral' | 'warning' }> = {
  active: { label: 'Preview', tone: 'success' },
  waiting: { label: 'Waiting for a Slot', tone: 'warning' },
  fork: { label: 'From a Fork', tone: 'neutral' },
  dismissed: { label: 'Dismissed', tone: 'neutral' },
}

function PullRequests({ projectId, previews }: { projectId: string; previews: PullRequestPreview[] }) {
  const navigate = useNavigate()
  if (previews.length === 0) {
    return (
      <p className="rounded-[18px] bg-surface-2/60 px-5 py-8 text-center text-[13px] text-fg-muted">
        No open pull requests. One opened to a branch this project builds gets its preview within a minute.
      </p>
    )
  }
  return (
    <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
      {previews.map((p) => {
        const st = STATE[p.state]
        return (
          <li key={p.id} className="flex min-h-[64px] items-center gap-3 px-5 py-3">
            <GitPullRequest className="size-4 shrink-0 text-fg-muted" aria-hidden />
            <div className="min-w-0 flex-1">
              <p className="flex items-center gap-2 text-[14px] font-medium">
                <span className="text-fg-muted">#{p.number}</span>
                <span className="truncate">{p.title}</span>
              </p>
              <p className="mt-0.5 flex items-center gap-1.5 truncate text-[12px] text-fg-subtle">
                <span className="font-mono">{p.headRef}</span>
                <ArrowRight className="size-3" aria-hidden />
                <span className="font-mono">{p.baseRef}</span>
                <span>· {p.author} · {relativeTime(p.updatedAt)}</span>
              </p>
            </div>
            <Badge tone={st.tone}>{st.label}</Badge>
            {p.state === 'active' && p.environmentId && (
              <Button
                size="sm"
                onClick={() => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: p.environmentId } })}
              >
                Open
              </Button>
            )}
            <a
              href={p.url}
              target="_blank"
              rel="noreferrer"
              aria-label={`Pull request #${p.number} on GitHub`}
              className="inline-flex size-8 items-center justify-center rounded-[8px] text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
            >
              <ExternalLink className="size-4" />
            </a>
          </li>
        )
      })}
    </ul>
  )
}
