// Backup schedules in words. A schedule is a cron expression in UTC; the presets cover what most
// people want, and any other expression is still accepted as "custom".

export const SCHEDULE_PRESETS = [
  { id: 'daily', label: 'Every day', cron: '17 3 * * *' },
  { id: 'six-hours', label: 'Every 6 hours', cron: '17 */6 * * *' },
  { id: 'hourly', label: 'Every hour', cron: '17 * * * *' },
  { id: 'off', label: 'Off', cron: '' },
] as const

export type SchedulePreset = (typeof SCHEDULE_PRESETS)[number]['id'] | 'custom'

export function presetOf(cron: string | undefined): SchedulePreset {
  return SCHEDULE_PRESETS.find((p) => p.cron === (cron ?? '').trim())?.id ?? 'custom'
}

/** "every day", "every hour", or the expression itself. */
export function describeSchedule(cron: string | undefined): string {
  const p = SCHEDULE_PRESETS.find((x) => x.cron === (cron ?? '').trim())
  return p ? p.label.toLowerCase() : `on ${cron}`
}

/**
 * How much data losing the server can cost, in words: what the person needs to know about their
 * backups. pitr: Postgres archives its WAL continuously; offsite: copies leave the server.
 */
export function lossIfServerLost(cron: string | undefined, pitr: boolean, offsite: boolean): string {
  if (!offsite) return 'everything: the backups are on this server too. An owner can keep copies elsewhere under Settings → Backups.'
  if (pitr) return 'about the last minute of writes (the write-ahead log leaves the server every minute).'
  switch (presetOf(cron)) {
    case 'hourly':
      return 'up to an hour of writes.'
    case 'six-hours':
      return 'up to 6 hours of writes.'
    case 'daily':
      return 'up to a day of writes.'
    case 'off':
      return 'everything since the last manual backup: no backups are scheduled.'
    default:
      return 'the writes since the last scheduled backup.'
  }
}
