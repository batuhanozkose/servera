import { useQuery } from '@tanstack/react-query'
import { ShieldAlert } from 'lucide-react'
import { EmptyState } from '@/components/ui/EmptyState'
import { meQuery } from '@/lib/queries'
import { ApiTokensSection } from './ApiTokensSection'
import { BackupTargetSection } from './BackupTargetSection'
import { ControlPlaneBackupsCard } from './ControlPlaneBackupsCard'
import { GitHubSection } from './GitHubSection'
import { NotificationsSection } from './NotificationsSection'
import { RecoveryKeyCard } from './RecoveryKeyCard'

export function SettingsPage() {
  const me = useQuery(meQuery)
  const isOwner = me.data?.workspaces.some((w) => w.role === 'owner') ?? false
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-3xl px-8 py-10">
        <div className="mb-8">
          <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
          <p className="mt-1 text-[13px] text-fg-muted">Your API tokens, and installation-wide settings that only owners can change.</p>
        </div>
        <div className="mb-10">
          <ApiTokensSection />
        </div>
        {me.data && !isOwner ? (
          <EmptyState
            icon={<ShieldAlert className="size-5" />}
            title="Owners only"
            description="Ask an owner of this Servera installation to manage backups and the recovery key."
          />
        ) : (
          <div className="flex flex-col gap-10">
            <NotificationsSection />
            <GitHubSection />
            <section aria-labelledby="settings-backups-title" className="flex flex-col gap-4">
              <div>
                <h2 id="settings-backups-title" className="text-[16px] font-semibold tracking-tight">
                  Backups
                </h2>
                <p className="mt-1 text-[13px] text-fg-muted">
                  Database backups and Postgres WAL are encrypted on this server and copied to off-site storage, so
                  they survive the loss of the machine. The storage provider only ever sees ciphertext.
                </p>
              </div>
              <RecoveryKeyCard />
              <BackupTargetSection />
              <ControlPlaneBackupsCard />
            </section>
          </div>
        )}
      </div>
    </div>
  )
}
