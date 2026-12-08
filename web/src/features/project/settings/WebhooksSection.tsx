import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Pencil, Plus, Send, Trash2, Webhook as WebhookIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { ErrorState } from '@/components/ui/EmptyState'
import { Switch } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import type { Environment, Webhook } from '@/lib/types'
import { SectionHeader } from './SettingsPage'
import { WebhookSheet } from './WebhookSheet'

const formatLabel: Record<string, string> = { slack: 'Slack', discord: 'Discord', servera: 'JSON' }

/** The project's outgoing webhooks: what each sends, where, and how its last delivery went. */
export function WebhooksSection({ projectId, environments }: { projectId: string; environments: Environment[] }) {
  const qc = useQueryClient()
  const [fresh, markFresh] = useFresh()
  const key = ['project', projectId, 'webhooks']
  const hooks = useQuery({ queryKey: key, queryFn: () => api.webhooks(projectId) })
  const [sheet, setSheet] = useState<Webhook | 'new' | null>(null)
  const [secret, setSecret] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<Webhook | null>(null)
  const refresh = () => void qc.invalidateQueries({ queryKey: key })
  const catalog = hooks.data?.catalog ?? []

  const toggle = useMutation({
    mutationFn: (w: Webhook) => api.updateWebhook(w.id, { enabled: !w.enabled }),
    onSuccess: refresh,
    onError: (e) => toast.error(errorMessage(e)),
  })
  const test = useMutation({
    mutationFn: (w: Webhook) => api.testWebhook(w.id),
    onSuccess: (d) => {
      refresh()
      if (d.error) toast.error(`Test failed: ${d.error}`)
      else toast.success(`Delivered (${d.statusCode})`)
    },
  })
  const del = useMutation({
    mutationFn: (w: Webhook) => api.deleteWebhook(w.id),
    onSuccess: (_r, w) => {
      setDeleting(null)
      withViewTransition(() =>
        qc.setQueryData<{ webhooks: Webhook[] }>(key, (d) => (d ? { ...d, webhooks: d.webhooks.filter((x) => x.id !== w.id) } : d)),
      )
      refresh()
    },
  })

  const summary = (w: Webhook) => {
    const n = w.events.length
    const events = n === catalog.length ? 'Every event' : `${n} event${n === 1 ? '' : 's'}`
    const envs =
      w.environmentIds.length === 0
        ? 'all environments'
        : environments
            .filter((e) => w.environmentIds.includes(e.id))
            .map((e) => e.name)
            .join(', ')
    return `${events} · ${envs}`
  }

  return (
    <>
      <SectionHeader
        title="Webhooks"
        info="Send this project's events to a URL. Slack and Discord URLs get messages in their own format; any other URL gets JSON, signed with X-Servera-Signature using the webhook's secret."
        action={
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setSheet('new')} disabled={!hooks.data}>
            New Webhook
          </Button>
        }
      />

      {secret && (
        <div className="mb-5 rounded-[18px] bg-surface-2/60 p-5 shadow-[inset_0_0_0_1px_var(--border)]" role="status">
          <p className="text-[14px] font-semibold">Signing secret, shown once</p>
          <CopyField value={secret} label="Copy secret" className="mt-3" />
        </div>
      )}

      {hooks.isPending ? (
        <SkeletonRows rows={2} />
      ) : hooks.isError ? (
        <ErrorState message={errorMessage(hooks.error)} onRetry={() => void hooks.refetch()} />
      ) : hooks.data.webhooks.length === 0 ? (
        <div className="flex flex-col items-center rounded-[18px] border border-dashed border-border-strong px-6 py-14 text-center">
          <WebhookIcon className="size-6 text-fg-subtle" />
          <p className="mt-3 text-[14px] text-fg-muted">No webhooks yet</p>
        </div>
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
          {hooks.data.webhooks.map((w) => (
            <li
              key={w.id}
              style={{ viewTransitionName: `webhook-${w.id}` }}
              className={cn('flex min-h-[72px] items-center gap-4 px-5 py-3', fresh === w.id && 'animate-row-fresh')}
            >
              <div className="min-w-0 flex-1">
                <p className="flex items-center gap-2 text-[14.5px] font-medium">
                  <span className="truncate">{w.name || w.url}</span>
                  <span className="rounded-[6px] bg-surface-3 px-1.5 py-0.5 text-[11px] font-semibold text-fg-muted">{formatLabel[w.format] ?? 'JSON'}</span>
                </p>
                <p className="mt-0.5 truncate text-[12.5px] text-fg-muted">
                  {w.name && <span className="font-mono">{w.url} · </span>}
                  {summary(w)}
                </p>
              </div>
              <span className="flex w-36 items-center gap-1.5 text-[12px] text-fg-muted" title={w.lastError || undefined}>
                {w.lastDeliveryAt ? (
                  <>
                    <span className={w.lastError ? 'size-2 rounded-full bg-danger' : 'size-2 rounded-full bg-success'} />
                    {w.lastError ? 'Failed' : 'Delivered'} {relativeTime(w.lastDeliveryAt)}
                  </>
                ) : (
                  'Nothing sent yet'
                )}
              </span>
              <Switch checked={w.enabled} onChange={() => toggle.mutate(w)} label={w.enabled ? 'Pause webhook' : 'Resume webhook'} />
              <MenuRoot>
                <MenuTrigger
                  aria-label={`${w.name || w.url} options`}
                  className="inline-flex size-8 items-center justify-center rounded-[9px] text-fg-muted hover:bg-surface-3 hover:text-fg"
                >
                  <Ellipsis className="size-4" />
                </MenuTrigger>
                <MenuContent align="end">
                  <MenuItem icon={<Pencil />} onSelect={() => setSheet(w)}>
                    Edit…
                  </MenuItem>
                  <MenuItem icon={<Send />} onSelect={() => test.mutate(w)}>
                    Send Test
                  </MenuItem>
                  <MenuSeparator />
                  <MenuItem icon={<Trash2 />} danger onSelect={() => setDeleting(w)}>
                    Delete…
                  </MenuItem>
                </MenuContent>
              </MenuRoot>
            </li>
          ))}
        </ul>
      )}

      {hooks.data && (
        <WebhookSheet
          open={sheet !== null}
          onOpenChange={(o) => !o && setSheet(null)}
          projectId={projectId}
          environments={environments}
          catalog={catalog}
          webhook={sheet && sheet !== 'new' ? sheet : undefined}
          onSaved={(res) => {
            setSheet(null)
            refresh()
            if (res.secret && res.webhook.format === 'servera') setSecret(res.secret)
            markFresh(res.webhook.id)
          }}
        />
      )}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && setDeleting(null)}
        title="Delete this webhook?"
        description={deleting ? `${deleting.name || deleting.url} stops receiving events.` : undefined}
        confirmLabel="Delete Webhook"
        danger
        loading={del.isPending}
        onConfirm={() => deleting && del.mutate(deleting)}
      />
    </>
  )
}
