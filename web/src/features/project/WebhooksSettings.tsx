import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Switch } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'

const EVENT_LABELS: Record<string, string> = {
  'deployment.succeeded': 'Deploy succeeded',
  'deployment.failed': 'Deploy failed',
  'deployment.crashed': 'Crashed',
  'deployment.recovered': 'Recovered',
  'backup.failed': 'Backup failed',
  'backup.drill_failed': 'Restore drill failed',
  'monitor.triggered': 'Monitor alert',
  'monitor.resolved': 'Monitor resolved',
}

/** Outgoing webhooks of a project: deploy, backup and monitor events (Slack and Discord URLs supported). */
export function WebhooksSettings({ projectId }: { projectId: string }) {
  const qc = useQueryClient()
  const key = ['project', projectId, 'webhooks']
  const hooks = useQuery({ queryKey: key, queryFn: () => api.webhooks(projectId) })
  const [url, setUrl] = useState('')
  const [events, setEvents] = useState<string[] | null>(null)
  const [secret, setSecret] = useState<string | null>(null)
  const [toDelete, setToDelete] = useState<string | null>(null)
  const refresh = () => void qc.invalidateQueries({ queryKey: key })
  const all = hooks.data?.events ?? []
  const chosen = events ?? all

  const create = useMutation({
    mutationFn: () => api.createWebhook(projectId, { url: url.trim(), events: chosen.length === all.length ? [] : chosen }),
    onSuccess: (r) => {
      setSecret(r.secret)
      setUrl('')
      setEvents(null)
      refresh()
    },
  })
  const update = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => api.updateWebhook(id, { enabled }),
    onSuccess: refresh,
  })
  const test = useMutation({
    mutationFn: api.testWebhook,
    onSuccess: (d) => {
      if (d.error) toast.error(`Delivery failed: ${d.error}`)
      else toast.success(`Delivered (HTTP ${d.statusCode}, ${d.durationMs} ms)`)
      refresh()
    },
  })
  const del = useMutation({
    mutationFn: api.deleteWebhook,
    onSuccess: () => {
      setToDelete(null)
      refresh()
    },
  })

  if (hooks.isPending) return <SkeletonRows rows={3} />
  if (hooks.isError) return <ErrorState message={errorMessage(hooks.error)} />

  return (
    <div className="flex flex-col gap-5">
      <p className="text-[13px] text-fg-muted">
        Servera POSTs a JSON event to each URL when a deployment succeeds, fails or crashes, a backup fails, or a monitor
        changes state. Slack and Discord webhook URLs receive a formatted message instead. Requests are signed with{' '}
        <code>X-Servera-Signature</code>.
      </p>
      {hooks.data.webhooks.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {hooks.data.webhooks.map((h) => (
            <li key={h.id} className="flex items-center gap-3 px-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2 text-[13px]">
                  <span className="truncate font-mono">{h.url}</span>
                  <Badge>{h.format}</Badge>
                </div>
                <div className="mt-0.5 text-xs text-fg-subtle">
                  {h.events.length === all.length ? 'All events' : h.events.map((e) => EVENT_LABELS[e] ?? e).join(', ')}
                  {h.lastDeliveryAt && (
                    <>
                      {' · last delivery '}
                      <span className={h.lastError ? 'text-danger' : 'text-success'}>
                        {h.lastError ? `failed: ${h.lastError}` : 'ok'}
                      </span>{' '}
                      {relativeTime(h.lastDeliveryAt)}
                    </>
                  )}
                </div>
              </div>
              <Switch checked={h.enabled} onChange={(v) => update.mutate({ id: h.id, enabled: v })} label="Enabled" />
              <IconButton size="sm" label="Send a test event" onClick={() => test.mutate(h.id)}>
                <Send className="size-3.5" />
              </IconButton>
              <IconButton size="sm" label="Delete webhook" onClick={() => setToDelete(h.id)}>
                <Trash2 className="size-3.5" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      {secret && (
        <div className="rounded-lg border border-warning/40 bg-warning-soft p-3 text-[13px]">
          <p className="font-medium">Signing secret (shown once)</p>
          <div className="mt-1 flex items-center gap-2">
            <code className="truncate">{secret}</code>
            <CopyButton value={secret} label="Copy secret" />
          </div>
          <p className="mt-1 text-xs text-fg-muted">
            Verify: <code>sha256=HMAC_SHA256(secret, X-Servera-Timestamp + &quot;.&quot; + body)</code>
          </p>
        </div>
      )}
      <form
        className="flex flex-col gap-3 rounded-lg border border-border p-3"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <Field label="Webhook URL" htmlFor="wh-url" hint="HTTPS endpoint, Slack incoming webhook or Discord webhook URL.">
          <Input id="wh-url" type="url" required spellCheck={false} placeholder="https://hooks.slack.com/services/…" value={url} onChange={(e) => setUrl(e.target.value)} />
        </Field>
        <fieldset className="flex flex-wrap gap-x-4 gap-y-1.5">
          <legend className="mb-1 text-xs text-fg-muted">Events</legend>
          {all.map((e) => (
            <label key={e} className="flex items-center gap-1.5 text-[13px]">
              <input
                type="checkbox"
                checked={chosen.includes(e)}
                onChange={(ev) => setEvents(ev.target.checked ? [...chosen, e] : chosen.filter((x) => x !== e))}
              />
              {EVENT_LABELS[e] ?? e}
            </label>
          ))}
        </fieldset>
        {create.error && <ErrorState message={errorMessage(create.error)} />}
        <div>
          <Button type="submit" size="sm" variant="primary" icon={<Plus className="size-3.5" />} loading={create.isPending} disabled={!url.trim() || chosen.length === 0}>
            Add webhook
          </Button>
        </div>
      </form>
      <ConfirmDialog
        open={toDelete !== null}
        onOpenChange={(o) => !o && setToDelete(null)}
        title="Delete this webhook?"
        description="Events stop being sent to this URL."
        confirmLabel="Delete webhook"
        danger
        loading={del.isPending}
        onConfirm={() => toDelete && del.mutate(toDelete)}
      />
    </div>
  )
}
