import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Check, Cloud, Hand } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { dnsState } from '@/lib/domainState'
import { keys } from '@/lib/queries'
import { toneText } from '@/lib/status'
import type { CloudflareRecord, CutoverPlan, Environment, UUID } from '@/lib/types'

/**
 * "Switch to Servera" for one environment of a move from Railway (ADR 0025): what will happen, in
 * order, with every DNS change shown before it is made. The cutover itself runs on the server;
 * the panel follows it.
 */
export function CutoverDialog({
  open,
  onOpenChange,
  projectId,
  environment,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  projectId: UUID
  environment: Environment
}) {
  const qc = useQueryClient()
  const plan = useQuery({
    queryKey: [...keys.migration(projectId), 'cutover', environment.id],
    queryFn: () => api.cutoverPlan(projectId, environment.id),
    enabled: open,
    staleTime: 0,
    gcTime: 0,
  })
  const p = plan.data
  const manual = p?.domains.some((d) => d.mode === 'manual') ?? false
  // A pause only makes sense when there is something to stop; with records to change by hand the
  // site would stay down until they are changed, so it is offered but not chosen for you.
  const [pause, setPause] = useState<boolean | null>(null)
  const pauseOn = pause ?? !manual
  const [token, setToken] = useState('')
  const needsToken = !!p && !p.hasToken && ((pauseOn && p.apps.length > 0) || p.databases.length > 0)

  const start = useMutation({
    mutationFn: () => {
      const hashes: Record<string, string> = {}
      for (const d of p?.domains ?? []) if (d.mode === 'cloudflare' && d.plan) hashes[d.domainId] = d.plan.hash
      return api.startCutover(projectId, environment.id, {
        pause: pauseOn && (p?.apps.length ?? 0) > 0,
        hashes,
        token: token.trim() || undefined,
      })
    },
    meta: { silent: true },
    onSuccess: (m) => {
      qc.setQueryData(keys.migration(projectId), m)
      toast.success(`Switching ${environment.name} to Servera`)
      onOpenChange(false)
    },
    onError: (e) => {
      if (isApiError(e) && e.status === 409) void plan.refetch()
    },
  })

  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o) {
          setPause(null)
          setToken('')
          start.reset()
        }
        onOpenChange(o)
      }}
    >
      <DialogContent
        size="xl"
        title={`Switch ${environment.name} to Servera`}
        description="Servera does this in order. If a step fails before the domains are live, it puts everything back as it was."
      >
        {plan.isPending ? (
          <Skeleton className="h-48 w-full rounded-[16px]" />
        ) : plan.isError ? (
          <ErrorState message={errorMessage(plan.error)} onRetry={() => void plan.refetch()} />
        ) : p ? (
          <div className="flex max-h-[56vh] flex-col gap-6 overflow-y-auto pr-1">
            {p.blocker && <ErrorState message={p.blocker} />}

            {p.apps.length > 0 && (
              <section>
                <h3 className="mb-2.5 px-1 text-[13px] font-semibold">Railway&apos;s apps during the switch</h3>
                <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Railway's apps during the switch">
                  <Choice
                    on={pauseOn}
                    onSelect={() => setPause(true)}
                    title="Pause them"
                    badge={manual ? undefined : 'Recommended'}
                    text={
                      manual
                        ? 'Nothing written on Railway is lost, but the site is down until you change the records below.'
                        : 'Nothing written on Railway is lost. The site is unavailable for a minute or two.'
                    }
                  />
                  <Choice
                    on={!pauseOn}
                    onSelect={() => setPause(false)}
                    title="Keep them running"
                    text="No downtime. Anything written on Railway after the last copy starts is not brought over."
                  />
                </div>
                <p className="mt-2 px-1 text-[12px] text-fg-muted">
                  On Railway: {p.apps.join(', ')}. Move Back starts them again.
                </p>
              </section>
            )}

            <section>
              <h3 className="mb-2.5 px-1 text-[13px] font-semibold">What happens</h3>
              <ol className="divide-y divide-border overflow-hidden rounded-[16px] bg-surface-2/60 text-[13px]">
                {cutoverSteps(p, pauseOn, manual).map((st, i) => (
                  <li key={st.title} className="flex gap-3 px-4 py-3">
                    <span className="w-3 shrink-0 font-medium text-fg-subtle tabular-nums">{i + 1}</span>
                    <span className="min-w-0 flex-1">
                      <span className="font-medium">{st.title}</span>
                      {st.detail && <span className="mt-0.5 block text-[12.5px] leading-snug text-fg-muted">{st.detail}</span>}
                    </span>
                  </li>
                ))}
              </ol>
            </section>

            {p.domains.length > 0 && (
              <section>
                <h3 className="mb-2.5 px-1 text-[13px] font-semibold">Domains</h3>
                <ul className="divide-y divide-border overflow-hidden rounded-[16px] bg-surface-2/60">
                  {p.domains.map((d) => (
                    <DomainLine key={d.domainId} d={d} />
                  ))}
                </ul>
              </section>
            )}

            {needsToken && (
              <Field
                label="Railway API token"
                htmlFor="cutover-token"
                hint="The move no longer keeps one; it is needed to pause the apps and copy the data."
              >
                <Input
                  id="cutover-token"
                  type="password"
                  autoComplete="off"
                  spellCheck={false}
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
              </Field>
            )}
            {start.error && <ErrorState message={errorMessage(start.error)} />}
          </div>
        ) : null}
        <DialogFooter>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            variant="primary"
            loading={start.isPending}
            disabled={!p || !!p.blocker || (needsToken && !token.trim())}
            onClick={() => start.mutate()}
          >
            Switch to Servera
          </Button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

function Choice({ on, onSelect, title, text, badge }: { on: boolean; onSelect: () => void; title: string; text: string; badge?: string }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      onClick={onSelect}
      className={cn(
        'flex flex-col items-start gap-1 rounded-[14px] px-4 py-3.5 text-left transition-colors',
        on ? 'bg-accent-soft shadow-[inset_0_0_0_1.5px_var(--accent)]' : 'bg-surface-2/60 hover:bg-surface-2',
      )}
    >
      <span className="flex w-full items-center gap-2">
        <span className="text-[13.5px] font-semibold">{title}</span>
        {badge && <span className="text-[11.5px] font-medium text-fg-muted">{badge}</span>}
        {on && <Check className="ml-auto size-4" aria-hidden />}
      </span>
      <span className="text-[12.5px] leading-snug text-fg-muted">{text}</span>
    </button>
  )
}

function cutoverSteps(p: CutoverPlan, pause: boolean, manual: boolean): Array<{ title: string; detail?: string }> {
  const cloudflare = p.domains.filter((d) => d.mode === 'cloudflare')
  const out: Array<{ title: string; detail?: string }> = []
  if (pause && p.apps.length > 0) out.push({ title: 'Pause the apps on Railway' })
  if (p.databases.length > 0) {
    out.push({
      title: 'Copy the data a last time',
      detail: `${p.databases.join(', ')}. A backup of each is taken here first, and the rows are counted on both sides.`,
    })
  }
  if (cloudflare.length > 0) {
    out.push({ title: 'Point the domains here', detail: 'In Cloudflare, as shown below. The records they replace are kept for Move Back.' })
    out.push({ title: 'Wait for the certificates', detail: 'Usually under a minute. Without them, everything is put back.' })
  }
  if (cloudflare.some((d) => d.proxy)) out.push({ title: "Turn Cloudflare's proxy back on" })
  if (manual) out.push({ title: 'You change the remaining records', detail: 'Shown below; each domain shows Live once it points here.' })
  if (out.length === 0) out.push({ title: 'Mark the environment as moved', detail: 'There is no data to copy and no domain to switch.' })
  return out
}

function record(r?: CloudflareRecord) {
  if (!r) return ''
  return `${r.type} ${r.content}${r.proxied ? ' (proxied)' : ''}`
}

function DomainLine({ d }: { d: CutoverPlan['domains'][number] }) {
  const now = dnsState(d.state, d.provider)
  const changes = d.plan?.changes.filter((c) => c.action !== 'keep') ?? []
  return (
    <li className="px-4 py-3.5">
      <div className="flex items-center gap-3">
        <span className="min-w-0 flex-1">
          <span className="block truncate font-mono text-[13px]">{d.hostname}</span>
          <span className="text-[12px] text-fg-muted">
            {d.service} · <span className={toneText[now.tone]}>{now.label}</span>
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-1.5 text-[12.5px] font-medium text-fg-muted">
          {d.mode === 'cloudflare' && (
            <>
              <Cloud className="size-3.5" aria-hidden /> Servera switches it
            </>
          )}
          {d.mode === 'manual' && (
            <>
              <Hand className="size-3.5" aria-hidden /> You change it
            </>
          )}
          {d.mode === 'here' && (
            <span className="inline-flex items-center gap-1 text-success">
              <Check className="size-3.5" aria-hidden /> Already points here
            </span>
          )}
        </span>
      </div>
      {d.mode === 'cloudflare' && changes.length > 0 && (
        <ul className="mt-2 flex flex-col gap-1 font-mono text-[11.5px] text-fg-muted">
          {changes.map((c, i) => (
            <li key={i} className="flex flex-wrap items-center gap-1.5">
              {c.before && <span className={c.action === 'delete' ? 'line-through' : undefined}>{record(c.before)}</span>}
              {c.before && c.after && <ArrowRight className="size-3" aria-hidden />}
              {c.after && <span className="text-fg">{record(c.after)}</span>}
            </li>
          ))}
          {d.proxy && <li className="font-sans">The proxy goes back on once the certificate is in place.</li>}
        </ul>
      )}
      {d.mode === 'manual' && (
        <>
          {(d.records ?? []).map((r) => (
            <div key={r.type + r.value} className="mt-2 flex items-center gap-2 rounded-[10px] bg-surface px-3 py-1.5 font-mono text-[12px]">
              <span className="text-fg-muted">{r.type}</span>
              <span className="truncate">{r.name}</span>
              <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-hidden />
              <span className="min-w-0 flex-1 truncate">{r.value}</span>
              <CopyButton value={r.value} />
            </div>
          ))}
          {d.note && <p className="mt-1.5 text-[12px] text-fg-muted">{d.note}</p>}
        </>
      )}
    </li>
  )
}
