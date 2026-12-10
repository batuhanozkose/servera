/** What started a deployment, in words (experience.md, "Language"). */
export function triggerName(trigger: string): string {
  const names: Record<string, string> = {
    manual: 'deployed by hand',
    push: 'from a push',
    create: 'when created',
    import: 'imported',
    redeploy: 'redeployed',
    rollback: 'rolled back',
    restore: 'restored after a failed deployment',
    rebuild: 'by a database rebuild',
    config: 'after a settings change',
    move: 'moved to another server',
    'move-rollback': 'moved back to its server',
    failover: 'took over after its server was lost',
    'standby-follow': 'to follow its database',
    'image-update': 'to a newer image',
    schedule: 'on schedule',
    'data-import': 'after its data was imported',
    'password-rotation': 'after a password change',
    'bucket-credentials': 'after new bucket credentials',
    'bucket-recreated': 'after its bucket was recreated',
  }
  return names[trigger] ?? trigger
}
