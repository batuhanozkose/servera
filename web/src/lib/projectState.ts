import type { ProjectListItem } from './types'
import type { StatusInfo } from './status'

/**
 * A project's state in one phrase (experience.md, "Clarity"): silence is the good state, so a
 * healthy project's dot is hidden in the sidebar and its sentence is calm.
 */
export function projectState(p: Pick<ProjectListItem, 'services' | 'running' | 'deploying' | 'failing'>): StatusInfo & { quiet: boolean } {
  if (p.failing > 0) {
    return { label: p.failing === 1 ? '1 needs attention' : `${p.failing} need attention`, tone: 'danger', busy: false, quiet: false }
  }
  if (p.deploying > 0) return { label: 'Deploying', tone: 'warning', busy: true, quiet: false }
  if (p.services === 0) return { label: 'Empty', tone: 'neutral', busy: false, quiet: true }
  if (p.running > 0) return { label: p.running === 1 ? 'Running' : `${p.running} running`, tone: 'success', busy: false, quiet: true }
  return { label: 'Not deployed', tone: 'neutral', busy: false, quiet: true }
}
