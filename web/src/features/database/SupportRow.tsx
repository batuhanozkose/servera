import { TriangleAlert } from 'lucide-react'
import type { Support } from '@/lib/types'

/** "30 Apr 2034" from "2034-04-30", in the reader's language. */
function day(iso: string): string {
  const [y, m, d] = iso.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
}

/**
 * How long the release a database runs is supported, from the version catalog (ADR 0029): a row of
 * a version list. Amber within six months of the end and after it (experience.md, "Attention").
 */
export function SupportRow({ name, support }: { name: string; support?: Support }) {
  if (!support || support.state === 'unknown' || !support.eol) return null
  const release = `${name} ${support.cycle}`
  return (
    <>
      <dt className="text-fg-muted">Support</dt>
      {support.state === 'supported' ? (
        <dd>
          Until {day(support.eol)}
          <span className="text-fg-muted"> · security fixes for {release}</span>
        </dd>
      ) : (
        <dd className="flex items-start gap-1.5 text-warning">
          <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
          <span>
            {support.state === 'ended'
              ? `Ended on ${day(support.eol)}: ${release} gets no more security fixes. Upgrade it.`
              : `Ends on ${day(support.eol)}: plan the upgrade before then.`}
          </span>
        </dd>
      )}
    </>
  )
}
