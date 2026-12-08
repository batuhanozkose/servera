import type { MigrationCopy, MigrationEnv } from '@/lib/types'
import type { Tone } from '@/lib/status'

const UNITS = {
  postgres: ['table', 'row'],
  mongo: ['collection', 'document'],
  redis: ['database', 'key'],
} as const

/** What a copy of a database from Railway did and verified, in a phrase and a tone. */
export function copySummary(copy: MigrationCopy | undefined, engine: keyof typeof UNITS): { text: string; tone: Tone; busy: boolean } {
  if (!copy) return { text: 'Not copied yet', tone: 'neutral', busy: false }
  if (copy.state === 'running') return { text: 'Copying…', tone: 'warning', busy: true }
  if (copy.state === 'failed') return { text: copy.error || 'The copy failed', tone: 'danger', busy: false }
  const counts = copy.counts ?? []
  if (counts.length === 0) return { text: 'Copied', tone: 'success', busy: false }
  const [unit, item] = UNITS[engine]
  const total = counts.reduce((n, c) => n + Math.max(c.target, 0), 0)
  const differ = counts.filter((c) => c.source >= 0 && c.target >= 0 && c.source !== c.target)
  const n = (v: number, word: string) => `${v.toLocaleString('en-US')} ${v === 1 ? word : `${word}s`}`
  const head = engine === 'redis' ? n(total, item) : `${n(counts.length, unit)}, ${n(total, item)}`
  if (differ.length > 0) {
    return {
      text: `${head}: ${differ.length === 1 ? `${differ[0].name} differs` : `${differ.length} differ`} from Railway`,
      tone: 'warning',
      busy: false,
    }
  }
  if (counts.some((c) => c.source < 0 || c.target < 0)) return { text: `${head}, not all counted on Railway`, tone: 'success', busy: false }
  return { text: `${head}, the same as on Railway`, tone: 'success', busy: false }
}

/** The databases of an environment whose data the move copies. */
export function copiedDatabases(env: MigrationEnv) {
  return env.services.filter((s): s is typeof s & { engine: keyof typeof UNITS } => !!s.engine)
}
