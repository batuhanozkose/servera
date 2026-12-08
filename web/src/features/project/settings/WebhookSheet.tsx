import { useMutation, useQuery } from '@tanstack/react-query'
import { CircleAlert, Info, OctagonAlert, Plus, Send, TriangleAlert, X } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import type { Environment, Webhook, WebhookEventInfo, WebhookInput } from '@/lib/types'

/** What the receiver gets, from its URL: Slack and Discord their own messages, anything else signed JSON. */
function formatOf(url: string): { id: 'slack' | 'discord' | 'servera'; label: string } {
  try {
    const u = new URL(url)
    const host = u.hostname.toLowerCase()
    if (host === 'hooks.slack.com') return { id: 'slack', label: 'Slack message' }
    if ((host === 'discord.com' || host === 'discordapp.com' || host.endsWith('.discord.com')) && u.pathname.startsWith('/api/webhooks/'))
      return { id: 'discord', label: 'Discord message' }
  } catch {
    /* not a URL yet */
  }
  return { id: 'servera', label: 'Signed JSON' }
}

const severityIcon: Record<WebhookEventInfo['severity'], ReactNode> = {
  critical: <OctagonAlert className="size-4 text-danger" />,
  warning: <TriangleAlert className="size-4 text-warning" />,
  info: <Info className="size-4 text-[var(--series-1)]" />,
}

type HeaderRow = { name: string; value: string; existing: boolean; removed?: boolean }

/** Create or edit a webhook: where it goes, which environments and events, with which headers. */
export function WebhookSheet({
  open,
  onOpenChange,
  projectId,
  environments,
  catalog,
  webhook,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  projectId: string
  environments: Environment[]
  catalog: WebhookEventInfo[]
  webhook?: Webhook
  onSaved: (res: { webhook: Webhook; secret?: string }) => void
}) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={webhook ? 'Edit Webhook' : 'New Webhook'} size="xl">
        <WebhookForm
          projectId={projectId}
          environments={environments}
          catalog={catalog}
          webhook={webhook}
          onSaved={onSaved}
          onCancel={() => onOpenChange(false)}
        />
      </DialogContent>
    </DialogRoot>
  )
}

function WebhookForm({
  projectId,
  environments,
  catalog,
  webhook,
  onSaved,
  onCancel,
}: {
  projectId: string
  environments: Environment[]
  catalog: WebhookEventInfo[]
  webhook?: Webhook
  onSaved: (res: { webhook: Webhook; secret?: string }) => void
  onCancel: () => void
}) {
  const problems = catalog.filter((e) => e.severity !== 'info').map((e) => e.type)
  const [name, setName] = useState(webhook?.name ?? '')
  const [url, setUrl] = useState('')
  const [events, setEvents] = useState<string[]>(webhook?.events ?? problems)
  const [envs, setEnvs] = useState<string[]>(webhook?.environmentIds ?? [])
  const [headers, setHeaders] = useState<HeaderRow[]>((webhook?.headerNames ?? []).map((n) => ({ name: n, value: '', existing: true })))
  const groups = useMemo(() => [...new Set(catalog.map((e) => e.group))], [catalog])
  const format = formatOf(url)

  const input = (): WebhookInput => {
    const h: Record<string, string | null> = {}
    for (const row of headers) {
      const n = row.name.trim()
      if (!n) continue
      if (row.removed) h[n] = null
      else if (!row.existing || row.value) h[n] = row.value
    }
    return { name: name.trim(), events, environmentIds: envs, headers: h, ...(url.trim() ? { url: url.trim() } : {}) }
  }
  const save = useMutation({
    mutationFn: async () => {
      if (webhook) return { webhook: await api.updateWebhook(webhook.id, input()) }
      const res = await api.createWebhook(projectId, { ...input(), url: url.trim() })
      return { webhook: res.webhook, secret: res.secret }
    },
    onSuccess: onSaved,
    onError: (e) => toast.error(errorMessage(e)),
  })
  const test = useMutation({
    mutationFn: () => api.testWebhook(webhook!.id),
    onSuccess: (d) => (d.error ? toast.error(`Test failed: ${d.error}`) : toast.success(`Delivered (${d.statusCode})`)),
  })
  const deliveries = useQuery({
    queryKey: ['webhook-deliveries', webhook?.id],
    queryFn: () => api.webhookDeliveries(webhook!.id),
    enabled: !!webhook,
  })

  const toggle = (type: string) => setEvents((es) => (es.includes(type) ? es.filter((e) => e !== type) : [...es, type]))
  const preset = events.length === catalog.length ? 'all' : events.length === problems.length && problems.every((p) => events.includes(p)) ? 'problems' : 'custom'

  return (
    <form
      className="flex flex-col gap-7"
      onSubmit={(e) => {
        e.preventDefault()
        if (events.length === 0) return toast.error('Choose at least one event')
        save.mutate()
      }}
    >
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-4">
        <Field label="Name" htmlFor="wh-name">
          <Input id="wh-name" placeholder="Ops channel" maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="URL" htmlFor="wh-url">
          <div className="relative">
            <Input
              id="wh-url"
              type="url"
              required={!webhook}
              placeholder={webhook ? `${webhook.url} (unchanged)` : 'https://example.com/webhook'}
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              className="pr-36"
            />
            {(url || !webhook) && (
              <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 rounded-[6px] bg-surface-3 px-2 py-0.5 text-[11px] font-semibold text-fg-muted">
                {format.label}
              </span>
            )}
          </div>
        </Field>
      </div>

      <section>
        <div className="mb-2.5 flex items-center justify-between">
          <h3 className="text-[13px] font-semibold">Events</h3>
          <div className="inline-flex gap-1 rounded-[10px] bg-surface-2/70 p-1">
            {[
              ['problems', 'Problems', () => setEvents(problems)],
              ['all', 'Everything', () => setEvents(catalog.map((e) => e.type))],
            ].map(([id, label, go]) => (
              <button
                key={id as string}
                type="button"
                onClick={go as () => void}
                className={cn(
                  'h-7 rounded-[7px] px-3 text-[12.5px] font-medium',
                  preset === id ? 'bg-surface text-fg shadow-[0_1px_2px_rgb(0_0_0/0.2)]' : 'text-fg-muted hover:text-fg',
                )}
              >
                {label as string}
              </button>
            ))}
            <span className={cn('flex h-7 items-center rounded-[7px] px-3 text-[12.5px] font-medium', preset === 'custom' ? 'bg-surface text-fg' : 'text-fg-subtle')}>
              Custom
            </span>
          </div>
        </div>
        <div className="flex flex-col gap-4">
          {groups.map((g) => {
            const items = catalog.filter((e) => e.group === g)
            const on = items.filter((e) => events.includes(e.type)).length
            return (
              <div key={g} className="overflow-hidden rounded-[14px] bg-surface-2/60">
                <div className="flex items-center justify-between px-4 pt-3 pb-1.5">
                  <span className="text-[12px] font-semibold text-fg-muted">
                    {g} <span className="font-normal text-fg-subtle">· {on} of {items.length}</span>
                  </span>
                  <button
                    type="button"
                    className="text-[12px] font-medium text-fg-muted hover:text-fg"
                    onClick={() =>
                      setEvents((es) =>
                        on === items.length ? es.filter((e) => !items.some((i) => i.type === e)) : [...new Set([...es, ...items.map((i) => i.type)])],
                      )
                    }
                  >
                    {on === items.length ? 'None' : 'All'}
                  </button>
                </div>
                <div className="grid grid-cols-2 gap-1.5 p-1.5 pt-0">
                  {items.map((e) => {
                    const checked = events.includes(e.type)
                    return (
                      <button
                        key={e.type}
                        type="button"
                        role="checkbox"
                        aria-checked={checked}
                        onClick={() => toggle(e.type)}
                        className={cn(
                          'flex items-start gap-3 rounded-[10px] px-3 py-2.5 text-left transition-colors',
                          checked ? 'bg-surface shadow-[inset_0_0_0_1.5px_var(--accent)]' : 'hover:bg-surface/60',
                        )}
                      >
                        <span className="mt-0.5">{severityIcon[e.severity]}</span>
                        <span className="min-w-0 flex-1">
                          <span className="block text-[13.5px] font-medium">{e.label}</span>
                          <span className="mt-0.5 block text-[12px] leading-snug text-fg-muted">{e.description}</span>
                        </span>
                        <span
                          aria-hidden
                          className={cn(
                            'mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border',
                            checked ? 'border-accent bg-accent' : 'border-border-strong',
                          )}
                        >
                          {checked && <span className="size-1.5 rounded-full bg-accent-fg" />}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
      </section>

      <section>
        <h3 className="mb-2.5 text-[13px] font-semibold">Environments</h3>
        <div className="flex flex-wrap gap-1.5">
          <Chip on={envs.length === 0} onClick={() => setEnvs([])}>
            All environments
          </Chip>
          {environments.map((e) => (
            <Chip
              key={e.id}
              on={envs.includes(e.id)}
              onClick={() => setEnvs((xs) => (xs.includes(e.id) ? xs.filter((x) => x !== e.id) : [...xs, e.id]))}
            >
              {e.name}
            </Chip>
          ))}
        </div>
      </section>

      <section>
        <div className="mb-2.5 flex items-center justify-between">
          <h3 className="text-[13px] font-semibold">Headers</h3>
          <Button
            size="sm"
            variant="ghost"
            icon={<Plus className="size-3.5" />}
            onClick={() => setHeaders((h) => [...h, { name: '', value: '', existing: false }])}
          >
            Add Header
          </Button>
        </div>
        {headers.filter((h) => !h.removed).length === 0 ? (
          <p className="rounded-[12px] bg-surface-2/50 px-4 py-3 text-[12.5px] text-fg-subtle">None. Values are stored encrypted and never shown again.</p>
        ) : (
          <div className="flex flex-col gap-2">
            {headers.map((h, i) =>
              h.removed ? null : (
                <div key={i} className="grid grid-cols-[14rem_minmax(0,1fr)_auto] gap-2">
                  <Input
                    placeholder="Authorization"
                    value={h.name}
                    readOnly={h.existing}
                    onChange={(e) => setHeaders((xs) => xs.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))}
                    className="font-mono"
                  />
                  <Input
                    type="password"
                    autoComplete="off"
                    placeholder={h.existing ? '•••••••• (unchanged)' : 'Value'}
                    value={h.value}
                    onChange={(e) => setHeaders((xs) => xs.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))}
                    className="font-mono"
                  />
                  <button
                    type="button"
                    aria-label={`Remove ${h.name || 'header'}`}
                    onClick={() => setHeaders((xs) => xs.map((x, j) => (j === i ? (x.existing ? { ...x, removed: true } : { ...x, name: '', removed: true }) : x)))}
                    className="inline-flex size-9 shrink-0 items-center justify-center rounded-[10px] text-fg-muted hover:bg-surface-2 hover:text-fg"
                  >
                    <X className="size-4" />
                  </button>
                </div>
              ),
            )}
          </div>
        )}
      </section>

      {webhook && (deliveries.data?.length ?? 0) > 0 && (
        <section>
          <h3 className="mb-2.5 text-[13px] font-semibold">Recent deliveries</h3>
          <ul className="divide-y divide-border overflow-hidden rounded-[12px] bg-surface-2/50 text-[12.5px]">
            {deliveries.data!.slice(0, 6).map((d) => (
              <li key={d.id} className="flex items-center gap-3 px-4 py-2">
                {d.error ? <CircleAlert className="size-3.5 text-danger" /> : <span className="size-2 rounded-full bg-success" />}
                <span className="w-44 font-mono">{d.event}</span>
                <span className={cn('flex-1 truncate', d.error ? 'text-danger' : 'text-fg-muted')}>{d.error || `${d.statusCode} · ${d.durationMs} ms`}</span>
                <span className="text-fg-subtle">{relativeTime(d.createdAt)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <DialogFooter>
        {webhook && (
          <Button icon={<Send className="size-3.5" />} loading={test.isPending} onClick={() => test.mutate()} className="mr-auto">
            Send Test
          </Button>
        )}
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={save.isPending}>
          {webhook ? 'Save Webhook' : 'Create Webhook'}
        </Button>
      </DialogFooter>
    </form>
  )
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        'h-8 rounded-full px-3.5 text-[13px] font-medium transition-colors',
        on ? 'bg-accent text-accent-fg' : 'bg-surface-2 text-fg-muted hover:text-fg',
      )}
    >
      {children}
    </button>
  )
}
