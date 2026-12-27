import { serviceWords } from '@/lib/words'
import type { ProjectListItem } from '@/lib/types'

export interface ProjectNote {
  tone: 'success' | 'warning' | 'danger' | 'neutral'
  /** How it is, in one word. */
  label: string
  /** What stands beside the dot, only when there is something to say; the name of the project goes before it. */
  text?: string
  /** All of it, where there is room: "api is down in staging". */
  whole: string
  busy?: boolean
}

const FAILED = ['failed', 'crashed']
const BUSY = ['queued', 'building', 'deploying', 'waiting', 'moving']

/**
 * How a project is: nothing when it is well, else what is wrong or under way, in a word. Its card says
 * which service; the environment is named when it is not the one that is drawn there.
 */
export function projectNote(p: Pick<ProjectListItem, 'environments' | 'preview'>): ProjectNote {
  // A pull request's preview is listed, never counted for its project.
  const envs = (p.environments ?? []).filter((e) => !e.preview)
  const services = (p.preview ?? []).filter((s) => !s.elsewhere)
  // As the server has it: a project opens with production, else with its oldest environment.
  const opening = envs.find((e) => e.name.toLowerCase() === 'production') ?? envs[0]
  const worst = [...envs].sort((a, b) => b.failing - a.failing || b.deploying - a.deploying)[0]
  const at = worst && (worst.failing || worst.deploying) ? worst : opening
  if (!at || at.services === 0) return { tone: 'neutral', label: 'Empty', whole: 'Empty' }
  const drawn = at === opening
  const where = drawn ? '' : ` in ${at.name}`
  /** "api is down", or how many are, when it is not one that the card shows. */
  const which = (n: number, states: string[], does: string) => {
    const hit = drawn ? services.filter((s) => states.includes(s.status)) : []
    return `${n > 1 ? `${n} are` : `${hit.length === 1 ? hit[0].name : '1 service'} is`} ${does}${where}`
  }
  if (at.failing) return { tone: 'danger', label: 'Down', text: `Down${where}`, whole: which(at.failing, FAILED, 'down') }
  if (at.deploying) return { tone: 'warning', label: 'Deploying', busy: true, text: `Deploying${where}`, whole: which(at.deploying, BUSY, 'deploying') }
  if (at.running < at.services) {
    const some = `${at.running} of ${at.services} online`
    if (services.some((s) => s.state.is === 'unknown')) return { tone: 'neutral', label: serviceWords.unknown.label, text: serviceWords.unknown.label, whole: `${serviceWords.unknown.label}, ${some}` }
    if (at.running === 0) {
      const { label } = drawn && services.every((s) => s.state.is === 'none') ? serviceWords.none : serviceWords.stopped
      return { tone: 'neutral', label, whole: label }
    }
    return { tone: 'neutral', label: some, text: some, whole: some }
  }
  return { tone: 'success', label: 'Online', whole: 'Online' }
}
