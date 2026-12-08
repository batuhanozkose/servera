import type { Domain, DomainDNSState } from './types'
import type { Tone } from './status'

/**
 * A domain's state in words (experience.md, "Domains"): whether it really serves this service,
 * and if not, what is in the way. Only "live" is the good state; "local" is a dev address.
 */
export function domainState(d: Pick<Domain, 'dns'>): { label: string; tone: Tone; busy: boolean } {
  return dnsState(d.dns?.state, d.dns?.provider)
}

/** The same, from a DNS state and the provider it points to. */
export function dnsState(state: DomainDNSState | undefined, provider?: string): { label: string; tone: Tone; busy: boolean } {
  switch (state) {
    case 'live':
      return { label: 'Live', tone: 'success', busy: false }
    case 'local':
      return { label: 'Local', tone: 'neutral', busy: false }
    case 'ready':
      return { label: 'Waiting for certificate', tone: 'warning', busy: true }
    case 'proxied':
      return { label: 'Behind Cloudflare proxy', tone: 'warning', busy: false }
    case 'elsewhere':
      return { label: provider ? `Points to ${provider}` : 'Points elsewhere', tone: 'warning', busy: false }
    case 'missing':
      return { label: 'No DNS record', tone: 'warning', busy: false }
    case 'error':
      return { label: 'Check failed', tone: 'danger', busy: false }
    default:
      return { label: 'Checking…', tone: 'neutral', busy: true }
  }
}
