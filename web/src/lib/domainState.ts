import type { Domain } from './types'
import type { Tone } from './status'

/**
 * A domain's state in words (experience.md, "Domains"): whether it really serves this service,
 * and if not, what is in the way. Only "live" is the good state; "local" is a dev address.
 */
export function domainState(d: Pick<Domain, 'dns'>): { label: string; tone: Tone; busy: boolean } {
  const dns = d.dns
  switch (dns?.state) {
    case 'live':
      return { label: 'Live', tone: 'success', busy: false }
    case 'local':
      return { label: 'Local', tone: 'neutral', busy: false }
    case 'ready':
      return { label: 'Waiting for certificate', tone: 'warning', busy: true }
    case 'proxied':
      return { label: 'Behind Cloudflare proxy', tone: 'warning', busy: false }
    case 'elsewhere':
      return { label: dns.provider ? `Points to ${dns.provider}` : 'Points elsewhere', tone: 'warning', busy: false }
    case 'missing':
      return { label: 'No DNS record', tone: 'warning', busy: false }
    case 'error':
      return { label: 'Check failed', tone: 'danger', busy: false }
    default:
      return { label: 'Checking…', tone: 'neutral', busy: true }
  }
}
