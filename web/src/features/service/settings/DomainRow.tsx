import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Cloud, CloudOff, Copy, Gauge, LockKeyhole, LockKeyholeOpen, ShieldCheck, Trash2, Undo2 } from 'lucide-react'
import { useId, useState } from 'react'
import { Dot, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DoneButton } from '@/components/ui/DoneButton'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { Spinner } from '@/components/ui/Spinner'
import { api, errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { domainCopy, domainHref, domainState, openHost } from '@/lib/domainState'
import { absoluteDate, relativeTime } from '@/lib/format'
import { useMediaQuery } from '@/lib/mediaQuery'
import { useFlash } from '@/lib/motion'
import { cloudflareQuery, useIsAdmin } from '@/lib/queries'
import { rateLimitLabel } from '@/lib/rateLimit'
import type { Domain } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { CloudflareSetUp, MoveBackDialog, ProxyDialog } from './CloudflareDomain'
import { DNSRecords } from './DNSRecords'
import { addressUnknown, advice, foundText } from './domainAdvice'
import { Anchor } from './fields'
import { Host } from './Host'
import { RateLimitDialog } from './RateLimitDialog'
import { useDomainChange } from './useDomain'
import { useSettings } from './useSettings'

/** Where it is told: the installation's own setting, which no page of the dashboard has. */
const ADDRESS_GUIDE = 'https://github.com/servera-build/servera/blob/main/docs/guides/domains.md#the-record-to-create'

/** Its records are not there, or lead somewhere else. */
const TO_MAKE = ['missing', 'elsewhere', 'proxied']
/** Nothing to say about it: it serves, or that is not known yet. */
const QUIET = ['live', 'local', 'unchecked']

/**
 * A name the service is reached at. Its dot says how it is; short of Live, words say it too, and what
 * is to be done opens under the row.
 */
export function DomainRow({ d, fresh, onRemove }: { d: Domain; fresh?: boolean; onRemove: () => void }) {
  const { ctx, canEdit, target } = useSettings()
  const admin = useIsProjectAdmin(ctx.projectId)
  const panel = useId()
  const [open, setOpen] = useState(!!fresh && d.kind === 'custom')
  const [asking, setAsking] = useState<'limit' | 'proxy' | 'back'>()
  const protect = useDomainChange((on: boolean) => api.setDomainProtected(d.id, on))
  const unproxy = useDomainChange(() => api.proxyDomainCloudflare(d.id, false))
  const state = domainState(d)
  const unchecked = d.dns.state === 'unchecked'
  const off = !QUIET.includes(d.dns.state)
  // It works, and yet Cloudflare refused what Servera promised.
  const stuck = !off && !unchecked && !!d.cloudflare?.proxyTrouble
  // An address that names it comes for what is wrong with it.
  const [wanted, setWanted] = useState<string>()
  if (target !== wanted) {
    setWanted(target)
    if (target === d.hostname && off) setOpen(true)
  }
  const facts = [d.protected && 'team only', d.rateLimit && rateLimitLabel(d.rateLimit), d.targetPort && `port ${d.targetPort}`].filter(Boolean).join(' · ')
  const alone = facts.charAt(0).toUpperCase() + facts.slice(1)
  // They stand at the end of the row, unless it has a second line anyway or its name needs the room.
  const phone = useMediaQuery('(max-width: 639px)')
  const under = !!facts && (off || unchecked || stuck || phone || d.hostname.length > 40)
  const done = () => setAsking(undefined)
  const proxied = d.cloudflare?.created?.some((r) => r.proxied)
  // Local is as far as a domain comes whose certificate is not a public one.
  const stands = d.dns.state === 'live' || d.dns.state === 'local'
  return (
    <Anchor id={d.hostname}>
      <Row
        lead={
          // A local one works, as its name says: grey would mean that nobody can tell.
          d.dns.state !== 'local' && (
            <span className="flex w-5 justify-center">
              <Dot
                tone={state.tone}
                label={d.dns.certExpiresAt ? `${state.label}, certificate until ${absoluteDate(d.dns.certExpiresAt)}` : state.label}
                className={cn('is-now', state.busy && 'animate-pulse-dot')}
              />
            </span>
          )
        }
        title={
          // Every name under a wildcard is an address, it is none itself (ADR 0061).
          d.hostname.startsWith('*.') ? (
            <Host>{d.hostname}</Host>
          ) : (
            <a href={domainHref(d)} target="_blank" rel="noreferrer noopener" className="hover:underline">
              <Host>{openHost(d)}</Host>
            </a>
          )
        }
        note={
          off || unchecked || stuck ? (
            <>
              {stuck ? <span className="text-warning">Cloudflare proxy is off</span> : off ? <span className={state.tone === 'danger' ? 'text-danger' : 'text-warning'}>{state.label}</span> : state.label}
              {facts && ` · ${facts}`}
            </>
          ) : under ? (
            alone
          ) : undefined
        }
        value={under ? undefined : alone || undefined}
        menuLabel={`${d.hostname}: more`}
        menu={
          <>
            <MenuItem icon={<Copy />} onSelect={() => void copyText(domainCopy(d), 'Address')}>
              Copy Address
            </MenuItem>
            {!off && !stuck && !open && d.dns.state !== 'local' && (
              <MenuItem icon={<ShieldCheck />} onSelect={() => setOpen(true)}>
                DNS and Certificate
              </MenuItem>
            )}
            {canEdit && (
              <>
                <MenuItem icon={d.protected ? <LockKeyholeOpen /> : <LockKeyhole />} onSelect={() => protect.mutate(!d.protected)}>
                  {d.protected ? 'Open to Everyone' : 'Only This Project’s Team'}
                </MenuItem>
                <MenuItem icon={<Gauge />} onSelect={() => setAsking('limit')}>
                  Rate Limit…
                </MenuItem>
                {admin && d.cloudflare && (
                  <>
                    <MenuSeparator />
                    {proxied ? (
                      <MenuItem icon={<CloudOff />} onSelect={() => unproxy.mutate()}>
                        Turn Off Cloudflare Proxy
                      </MenuItem>
                    ) : (
                      <MenuItem icon={<Cloud />} disabled={!stands} hint={stands ? undefined : 'Once it is live'} onSelect={() => setAsking('proxy')}>
                        Turn On Cloudflare Proxy…
                      </MenuItem>
                    )}
                    {!!d.cloudflare.previous?.length && (
                      <MenuItem icon={<Undo2 />} onSelect={() => setAsking('back')}>
                        Move Back…
                      </MenuItem>
                    )}
                  </>
                )}
                <MenuSeparator />
                <MenuItem icon={<Trash2 />} danger onSelect={onRemove}>
                  Remove…
                </MenuItem>
              </>
            )}
          </>
        }
      >
        {(off || stuck || open) && (
          <Button size="sm" aria-expanded={open} aria-controls={panel} aria-label={`${open ? 'Close' : 'Set up'} ${d.hostname}`} onClick={() => setOpen(!open)} className="min-w-18">
            {open ? 'Close' : TO_MAKE.includes(d.dns.state) && d.records?.length ? 'Set Up' : 'Details'}
          </Button>
        )}
      </Row>
      {open && (
        <div id={panel} className="flex flex-col gap-4 pr-5 pb-5 pl-5 animate-expand sm:pl-14">
          <Details d={d} />
        </div>
      )}
      <RateLimitDialog d={d} open={asking === 'limit'} onClose={done} />
      {d.cloudflare && <ProxyDialog d={d} open={asking === 'proxy'} onClose={done} />}
      {d.cloudflare && <MoveBackDialog d={d} open={asking === 'back'} onClose={done} />}
    </Anchor>
  )
}

/** What a domain needs, or how it is: the record to make, what is there now, and another look. */
function Details({ d }: { d: Domain }) {
  const { ctx } = useSettings()
  const admin = useIsProjectAdmin(ctx.projectId)
  const { state, checkedAt, certExpiresAt, dnsHost } = d.dns
  const make = TO_MAKE.includes(state) || (state === 'unchecked' && d.kind === 'custom')
  const byServera = make && !!d.cloudflare
  const byCloudflare = make && !d.cloudflare && !!d.cloudflareZone && admin
  // Its DNS is there, and nobody has connected it: that is an installation admin's to do.
  const installationAdmin = useIsAdmin()
  const unknown = make && !byServera && addressUnknown(d)
  const couldBe = installationAdmin && make && dnsHost === 'Cloudflare' && !d.cloudflareZone
  const cloudflare = useQuery({ ...cloudflareQuery, enabled: couldBe, staleTime: 5 * 60_000 })
  const [checked, flashChecked] = useFlash()
  // Said beside its button.
  const check = useDomainChange(() => api.recheckDomain(d.id), { silent: true })
  const proxied = d.cloudflare?.created?.some((r) => r.proxied)
  return (
    <>
      <p className="max-w-xl text-body text-pretty text-fg-muted">
        {byServera && !(state === 'proxied' && proxied) ? 'Its record is in Cloudflare. Public DNS shows it within a few minutes, and Servera looks for it by itself.' : unknown ? 'Servera does not know this server’s public address.' : advice(d)}
        {unknown && installationAdmin && (
          <>
            {' '}
            <a href={ADDRESS_GUIDE} target="_blank" rel="noreferrer noopener" className="font-medium text-fg underline underline-offset-2">
              Tell It
            </a>
          </>
        )}
        {state === 'live' && certExpiresAt && ` It renews by itself before ${absoluteDate(certExpiresAt)}.`}
        {!make && d.cloudflare && ` Its record was set up through Cloudflare ${relativeTime(d.cloudflare.appliedAt)}${proxied ? ', proxied' : ''}.`}
        {d.cloudflare?.proxy && (state === 'live' || state === 'local' || d.cloudflare.proxyHeld ? ` Cloudflare’s proxy is not back on yet. ${d.cloudflare.proxyTrouble ?? ''}` : ' Cloudflare’s proxy goes back on once the domain is live.')}
        {couldBe && cloudflare.data?.connected === false && (
          <>
            {' '}
            <Link to="/settings/$pane" params={{ pane: 'domains' }} className="font-medium text-fg underline underline-offset-2">
              Connect Cloudflare
            </Link>{' '}
            and Servera does this for you.
          </>
        )}
      </p>
      {!byServera && d.records && d.records.length > 0 && state !== 'ready' && <DNSRecords records={d.records} />}
      {make && d.dns.found.length > 0 && <p className="text-caption text-fg-muted">
          Now: <Host>{foundText(d.dns.found)}</Host>
        </p>}
      <div className="flex min-h-8 flex-wrap items-center gap-x-3 gap-y-2">
        {state === 'unchecked' ? (
          <span className="flex items-center gap-2 text-caption text-fg-muted">
            <Spinner className="size-3.5" label="" /> Checking…
          </span>
        ) : (
          <>
            {byCloudflare && <CloudflareSetUp d={d} />}
            <DoneButton size="sm" done={checked} doneLabel="Checked" loading={check.isPending} onClick={() => check.mutate(undefined, { onSuccess: flashChecked })}>
              Check Again
            </DoneButton>
            {check.error ? (
              <span role="alert" className="text-caption text-danger">
                {errorMessage(check.error)}
              </span>
            ) : (
              checkedAt && <span className="text-caption text-fg-subtle">Checked {relativeTime(checkedAt)}</span>
            )}
          </>
        )}
      </div>
    </>
  )
}
