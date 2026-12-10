import type { SetupItemId } from '@/lib/types'

/**
 * What an owner sets up after creating the installation, in order. Each item's state comes from
 * the server (GET /setup/checklist), so the welcome steps, the checklist on Projects and Settings
 * always agree. The welcome steps group the two backup items into one page.
 */
export const SETUP_ITEMS: Record<SetupItemId, { title: string; why: string; step: WelcomeStep }> = {
  'two-step': {
    title: 'Two-step sign-in',
    why: 'A code from your phone after the password, so a stolen password alone does not open this installation.',
    step: 'security',
  },
  backups: {
    title: 'Off-site backups',
    why: 'Every database backup is encrypted and copied off this server, so it survives losing the machine.',
    step: 'backups',
  },
  'recovery-key': {
    title: 'Recovery key',
    why: 'The key that decrypts those backups. Keep it somewhere that does not depend on this server.',
    step: 'backups',
  },
  notifications: {
    title: 'Notifications',
    why: 'Where Servera tells you about failed deploys, an offline server, a full or failing disk.',
    step: 'notifications',
  },
  cloudflare: {
    title: 'Cloudflare',
    why: 'Custom domains on Cloudflare are set up from the dashboard in one step, and can be moved back.',
    step: 'cloudflare',
  },
  github: {
    title: 'GitHub',
    why: 'Build private repositories and deploy on every push.',
    step: 'github',
  },
  project: {
    title: 'First project',
    why: 'Import a project from Railway, or deploy from GitHub or a Docker image.',
    step: 'project',
  },
}

export const WELCOME_STEPS = ['security', 'backups', 'notifications', 'cloudflare', 'github', 'project'] as const
export type WelcomeStep = (typeof WELCOME_STEPS)[number]

export const STEP_TITLES: Record<WelcomeStep, { label: string; title: string; why: string }> = {
  security: {
    label: 'Sign-in',
    title: 'Protect your sign-in',
    why: 'This dashboard controls every server, database and secret here. Add a code from your phone after the password.',
  },
  backups: {
    label: 'Backups',
    title: 'Keep backups off this server',
    why: 'Servera backs up every database daily. Add a place to copy them to, encrypted, and keep the key that opens them.',
  },
  notifications: {
    label: 'Notifications',
    title: 'Hear about problems',
    why: 'A channel for failed deploys, crashes, an offline server, a full or failing disk.',
  },
  cloudflare: {
    label: 'Cloudflare',
    title: 'Connect Cloudflare',
    why: 'If your domains are on Cloudflare, Servera sets their DNS up for you after you confirm each change.',
  },
  github: {
    label: 'GitHub',
    title: 'Connect GitHub',
    why: 'Private repositories build on this server and deploy on every push.',
  },
  project: {
    label: 'First project',
    title: 'Bring in a project',
    why: 'Everything is ready. Import a whole project from Railway, or start one here.',
  },
}

/** Which checklist items a welcome step completes. */
export const STEP_ITEMS: Record<WelcomeStep, SetupItemId[]> = {
  security: ['two-step'],
  backups: ['backups', 'recovery-key'],
  notifications: ['notifications'],
  cloudflare: ['cloudflare'],
  github: ['github'],
  project: ['project'],
}
