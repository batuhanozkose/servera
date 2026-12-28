import { useMutation } from '@tanstack/react-query'
import { Fragment, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { CloudflarePlan, CloudflareRecord, Domain } from '@/lib/types'
import { DialogForm } from './DialogForm'
import { Host } from './Host'
import { useDomainChange } from './useDomain'

/*
 * A domain whose DNS is on the connected Cloudflare account (ADR 0023): the change is shown record by
 * record and made only when it is confirmed; afterwards the proxy can be turned on, and the records
 * that were there before put back.
 */

/** Reads what would change, then shows it to be confirmed. */
export function CloudflareSetUp({ d }: { d: Domain }) {
  const [open, setOpen] = useState(false)
  // What is shown stays while it is read again.
  const [p, setPlan] = useState<CloudflarePlan>()
  const plan = useMutation({
    mutationFn: () => api.domainCloudflarePlan(d.id),
    meta: { silent: true },
    onSuccess: (fresh) => {
      setPlan(fresh)
      setOpen(!fresh.done)
    },
  })
  const apply = useDomainChange((hash: string) => api.applyDomainCloudflare(d.id, hash), { silent: true })
  // The records can have changed since they were shown: then the ones there are now are.
  const submit = (hash: string) => () =>
    apply.mutateAsync(hash).catch((e: unknown) => {
      if (isApiError(e) && e.status === 409) plan.mutate()
      throw e
    })
  const replaces = p?.changes?.some((c) => c.before && c.action !== 'keep')
  return (
    <>
      <Button size="sm" variant="primary" loading={plan.isPending} onClick={() => plan.mutate()}>
        Set Up with Cloudflare
      </Button>
      {(plan.error || p?.done) && (
        <p role="status" className={cn('order-last w-full text-caption', plan.error ? 'text-danger' : 'text-fg-muted')}>
          {plan.error ? errorMessage(plan.error) : 'The records in Cloudflare already lead here.'}
        </p>
      )}
      <DialogRoot open={open} onOpenChange={setOpen}>
        {p && !p.done && (
          <DialogContent
            size="lg"
            title="Set Up with Cloudflare"
            description={
              (replaces ? `Only these records of ${d.hostname} change. Move Back puts them back as they were.` : `Servera makes this record in ${p.zone}.`) +
              (p.proxy ? ' Cloudflare’s proxy goes back on once the domain is live. For that, the zone’s SSL/TLS mode has to be Full (strict).' : '')
            }
          >
            <DialogForm submit="Apply" onSubmit={submit(p.hash)} onDone={() => setOpen(false)}>
              <Changes changes={p.changes ?? []} />
            </DialogForm>
          </DialogContent>
        )}
      </DialogRoot>
    </>
  )
}

const words = { create: 'Add', update: 'Change', delete: 'Remove', keep: 'Keep' } as const

function Changes({ changes }: { changes: NonNullable<CloudflarePlan['changes']> }) {
  return (
    <ul className="grid grid-cols-[auto_auto_minmax(0,1fr)] gap-x-4 text-body sm:grid-cols-[auto_auto_minmax(0,1fr)_auto]">
      {changes.map((c, i) => (
        <li key={i} className="col-span-full grid grid-cols-subgrid gap-y-1.5 border-t border-border py-3 first:border-t-0 first:pt-0">
          {c.before && <RecordLine word={words[c.action]} r={c.before} old={c.action !== 'keep'} />}
          {c.after && <RecordLine word={c.before ? 'to' : words[c.action]} r={c.after} />}
        </li>
      ))}
    </ul>
  )
}

/** One record in Cloudflare's own words: what it is, where it leads, whether the proxy stands before it. */
function RecordLine({ word, r, old }: { word?: string; r: CloudflareRecord; old?: boolean }) {
  return (
    <Fragment>
      <span className="font-medium">{word}</span>
      <span className="text-fg-muted">{r.type}</span>
      <span className={cn(old && 'text-fg-muted')}>
        <Host>{r.content}</Host>
      </span>
      <span className="text-fg-muted max-sm:col-start-3 max-sm:text-caption">{r.proxied ? 'Proxied' : 'DNS only'}</span>
    </Fragment>
  )
}

/** The proxy asks for something of the zone first, or visitors meet an error. */
export function ProxyDialog({ d, open, onClose }: { d: Domain; open: boolean; onClose: () => void }) {
  const turnOn = useDomainChange(() => api.proxyDomainCloudflare(d.id, true), { silent: true })
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
        turnOn.reset()
      }}
      title={`Turn On Cloudflare’s Proxy for ${d.hostname}?`}
      description="In Cloudflare, the zone’s SSL/TLS mode has to be Full (strict), or visitors get an error."
      confirmLabel="Turn On"
      loading={turnOn.isPending}
      onConfirm={() => turnOn.mutate(undefined, { onSuccess: onClose })}
    >
      {turnOn.error && <Failed error={turnOn.error} />}
    </ConfirmDialog>
  )
}

export function MoveBackDialog({ d, open, onClose }: { d: Domain; open: boolean; onClose: () => void }) {
  const back = useDomainChange(() => api.revertDomainCloudflare(d.id), { silent: true })
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
        back.reset()
      }}
      title={`Move ${d.hostname} Back?`}
      description="Servera puts these records back in Cloudflare and takes its own away. Visitors go to where the domain was before."
      confirmLabel="Move Back"
      loading={back.isPending}
      onConfirm={() => back.mutate(undefined, { onSuccess: onClose })}
    >
      <ul className="grid grid-cols-[auto_minmax(0,1fr)_auto] gap-x-4 gap-y-1.5 text-body">
        {(d.cloudflare?.previous ?? []).map((r) => (
          <li key={(r.id ?? '') + r.content} className="col-span-full grid grid-cols-subgrid">
            <span className="text-fg-muted">{r.type}</span>
            <Host>{r.content}</Host>
            <span className="text-fg-muted">{r.proxied ? 'Proxied' : 'DNS only'}</span>
          </li>
        ))}
      </ul>
      {back.error && <Failed error={back.error} />}
    </ConfirmDialog>
  )
}

function Failed({ error }: { error: Error }) {
  return (
    <p role="alert" className="text-caption break-words text-danger">
      {errorMessage(error)}
    </p>
  )
}
