import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BellRing, Plus, Send, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select, Switch } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'

const KINDS = [
  { value: 'slack', label: 'Slack', hint: 'Incoming webhook URL (hooks.slack.com/services/…)' },
  { value: 'discord', label: 'Discord', hint: 'Channel webhook URL (discord.com/api/webhooks/…)' },
  { value: 'telegram', label: 'Telegram', hint: 'Bot token from @BotFather and the chat ID to post to' },
  { value: 'email', label: 'Email', hint: 'Needs SMTP below' },
  { value: 'webhook', label: 'Webhook', hint: 'Signed JSON POST to any URL' },
] as const

const PLATFORM_LABELS: Record<string, string> = {
  'node.offline': 'Node offline',
  'node.online': 'Node back online',
  'node.disk_low': 'Disk low',
  'node.disk_ok': 'Disk OK again',
  'node.memory_high': 'Memory high',
  'node.memory_ok': 'Memory OK again',
  'platform.backup_failed': 'Servera backup failed',
}

/** Installation-wide notification channels, SMTP and active platform alerts (owners). */
export function NotificationsSection() {
  const qc = useQueryClient()
  const key = ['settings', 'notifications']
  const data = useQuery({ queryKey: key, queryFn: api.notifications, refetchInterval: 60_000 })
  const refresh = () => void qc.invalidateQueries({ queryKey: key })
  const [kind, setKind] = useState<string>('slack')
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [botToken, setBotToken] = useState('')
  const [chatId, setChatId] = useState('')
  const [email, setEmail] = useState('')
  const [scope, setScope] = useState<'all' | 'platform'>('all')
  const [secret, setSecret] = useState<string | null>(null)

  const create = useMutation({
    mutationFn: () =>
      api.createNotificationChannel({
        kind,
        name: name.trim(),
        url,
        botToken,
        chatId,
        email,
        events: scope === 'platform' ? (data.data?.platformEvents ?? []) : [],
      }),
    onSuccess: (r) => {
      setSecret(r.secret ?? null)
      setName('')
      setUrl('')
      setBotToken('')
      setChatId('')
      setEmail('')
      toast.success('Channel added')
      refresh()
    },
  })
  const toggle = useMutation({ mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => api.updateNotificationChannel(id, { enabled }), onSuccess: refresh })
  const del = useMutation({ mutationFn: api.deleteNotificationChannel, onSuccess: refresh })
  const test = useMutation({
    mutationFn: api.testNotificationChannel,
    onSuccess: (r) => {
      if (r.error) toast.error(`Delivery failed: ${r.error}`)
      else toast.success(`Delivered in ${r.durationMs} ms`)
      refresh()
    },
  })

  const smtp = data.data?.smtp
  const [smtpForm, setSmtpForm] = useState({ host: '', port: '587', username: '', password: '', from: '', tls: 'starttls' })
  const saveSMTP = useMutation({
    mutationFn: () => api.putSMTP({ ...smtpForm, port: Number(smtpForm.port) }),
    onSuccess: () => {
      toast.success('SMTP saved')
      refresh()
    },
  })

  if (data.isPending) return <SkeletonRows rows={3} />
  if (data.isError) return <ErrorState message={errorMessage(data.error)} />
  const d = data.data
  const kindInfo = KINDS.find((k) => k.value === kind)!

  return (
    <section aria-labelledby="settings-notifications-title" className="flex flex-col gap-4">
      <div>
        <h2 id="settings-notifications-title" className="text-[16px] font-semibold tracking-tight">
          Notifications
        </h2>
        <p className="mt-1 text-[13px] text-fg-muted">
          Where Servera reports problems: nodes going offline, disks filling up, memory pressure, failed backups of Servera
          itself, and (unless limited to platform alerts) every project&apos;s deploy, crash, backup and monitor events.
        </p>
      </div>

      {d.activeAlerts.length > 0 && (
        <ul className="flex flex-col gap-1.5 rounded-lg border border-danger/40 bg-danger-soft p-3 text-[13px]">
          {d.activeAlerts.map((a) => (
            <li key={a.key} className="flex items-start gap-2">
              <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-danger" aria-hidden />
              <span className="min-w-0 flex-1">{a.message}</span>
              <span className="shrink-0 text-xs text-fg-subtle">{relativeTime(a.since)}</span>
            </li>
          ))}
        </ul>
      )}

      {d.channels.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {d.channels.map((c) => (
            <li key={c.id} className="flex items-center gap-3 px-3 py-2.5 text-[13px]">
              <BellRing className="size-3.5 shrink-0 text-fg-muted" aria-hidden />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate font-medium">{c.name}</span>
                  <Badge>{c.kind}</Badge>
                  <span className="truncate text-xs text-fg-subtle">{c.target}</span>
                </div>
                <div className="text-xs text-fg-subtle">
                  {c.events.length === d.events.length
                    ? 'All events'
                    : c.events.every((e) => e in PLATFORM_LABELS)
                      ? 'Platform alerts'
                      : `${c.events.length} events`}
                  {c.lastDeliveryAt && (
                    <>
                      {' · last '}
                      <span className={c.lastError ? 'text-danger' : 'text-success'}>{c.lastError ? `failed: ${c.lastError}` : 'ok'}</span>{' '}
                      {relativeTime(c.lastDeliveryAt)}
                    </>
                  )}
                </div>
              </div>
              <Switch checked={c.enabled} onChange={(v) => toggle.mutate({ id: c.id, enabled: v })} label="Enabled" />
              <IconButton size="sm" label="Send a test notification" onClick={() => test.mutate(c.id)}>
                <Send className="size-3.5" />
              </IconButton>
              <IconButton size="sm" label="Delete channel" onClick={() => del.mutate(c.id)}>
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
        </div>
      )}

      <form
        className="flex flex-col gap-3 rounded-lg border border-border p-3"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <div className="grid grid-cols-[160px_1fr] gap-3">
          <Field label="Type" htmlFor="ch-kind">
            <Select id="ch-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
              {KINDS.map((k) => (
                <option key={k.value} value={k.value}>
                  {k.label}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Name" htmlFor="ch-name" hint={kindInfo.hint}>
            <Input id="ch-name" placeholder={`${kindInfo.label} alerts`} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        {(kind === 'slack' || kind === 'discord' || kind === 'webhook') && (
          <Field label="URL" htmlFor="ch-url">
            <Input id="ch-url" type="url" required spellCheck={false} value={url} onChange={(e) => setUrl(e.target.value)} />
          </Field>
        )}
        {kind === 'telegram' && (
          <div className="grid grid-cols-2 gap-3">
            <Field label="Bot token" htmlFor="ch-bot">
              <Input id="ch-bot" required spellCheck={false} placeholder="123456:ABC…" value={botToken} onChange={(e) => setBotToken(e.target.value)} />
            </Field>
            <Field label="Chat ID" htmlFor="ch-chat" hint="Your user ID, a group ID (negative) or @channelname">
              <Input id="ch-chat" required value={chatId} onChange={(e) => setChatId(e.target.value)} />
            </Field>
          </div>
        )}
        {kind === 'email' && (
          <Field label="Email address" htmlFor="ch-email">
            <Input id="ch-email" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
          </Field>
        )}
        <Field label="Send" htmlFor="ch-scope">
          <Select id="ch-scope" value={scope} onChange={(e) => setScope(e.target.value as 'all' | 'platform')}>
            <option value="all">Platform alerts and all project events</option>
            <option value="platform">Platform alerts only</option>
          </Select>
        </Field>
        {create.error && <ErrorState message={errorMessage(create.error)} />}
        <div>
          <Button type="submit" size="sm" variant="primary" icon={<Plus className="size-3.5" />} loading={create.isPending}>
            Add channel
          </Button>
        </div>
      </form>

      <form
        className="flex flex-col gap-3 rounded-lg border border-border p-3"
        onSubmit={(e) => {
          e.preventDefault()
          saveSMTP.mutate()
        }}
      >
        <div className="text-[13px] font-medium">
          SMTP for email channels{' '}
          {smtp?.configured ? <Badge tone="success">configured: {String(smtp.host)}</Badge> : <Badge>not configured</Badge>}
        </div>
        <div className="grid grid-cols-[1fr_90px_140px] gap-3">
          <Field label="Host" htmlFor="smtp-host">
            <Input id="smtp-host" required placeholder="smtp.example.com" value={smtpForm.host} onChange={(e) => setSmtpForm({ ...smtpForm, host: e.target.value })} />
          </Field>
          <Field label="Port" htmlFor="smtp-port">
            <Input id="smtp-port" type="number" required value={smtpForm.port} onChange={(e) => setSmtpForm({ ...smtpForm, port: e.target.value })} />
          </Field>
          <Field label="Security" htmlFor="smtp-tls">
            <Select id="smtp-tls" value={smtpForm.tls} onChange={(e) => setSmtpForm({ ...smtpForm, tls: e.target.value })}>
              <option value="starttls">STARTTLS (587)</option>
              <option value="tls">TLS (465)</option>
              <option value="none">None (local relay)</option>
            </Select>
          </Field>
        </div>
        <div className="grid grid-cols-3 gap-3">
          <Field label="Username" htmlFor="smtp-user">
            <Input id="smtp-user" autoComplete="off" value={smtpForm.username} onChange={(e) => setSmtpForm({ ...smtpForm, username: e.target.value })} />
          </Field>
          <Field label="Password" htmlFor="smtp-pass" hint="Leave empty to keep the stored one">
            <Input id="smtp-pass" type="password" autoComplete="new-password" value={smtpForm.password} onChange={(e) => setSmtpForm({ ...smtpForm, password: e.target.value })} />
          </Field>
          <Field label="From" htmlFor="smtp-from">
            <Input id="smtp-from" type="email" required placeholder="servera@example.com" value={smtpForm.from} onChange={(e) => setSmtpForm({ ...smtpForm, from: e.target.value })} />
          </Field>
        </div>
        {saveSMTP.error && <ErrorState message={errorMessage(saveSMTP.error)} />}
        <div>
          <Button type="submit" size="sm" loading={saveSMTP.isPending}>
            Save SMTP
          </Button>
        </div>
      </form>
    </section>
  )
}
