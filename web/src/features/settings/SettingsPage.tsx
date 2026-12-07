import { useQuery } from '@tanstack/react-query'
import { Archive, Bell, GitBranch, KeyRound, ShieldAlert } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { EmptyState } from '@/components/ui/EmptyState'
import { cn } from '@/lib/cn'
import { meQuery } from '@/lib/queries'
import { ApiTokensSection } from './ApiTokensSection'
import { BackupTargetSection } from './BackupTargetSection'
import { ControlPlaneBackupsCard } from './ControlPlaneBackupsCard'
import { GitHubSection } from './GitHubSection'
import { NotificationsSection } from './NotificationsSection'
import { RecoveryKeyCard } from './RecoveryKeyCard'

type Pane = 'backups' | 'github' | 'notifications' | 'tokens'

interface PaneInfo {
  id: Pane
  title: string
  icon: ReactNode
  /** One sentence: what this pane controls (experience.md, "Settings"). */
  summary: string
  ownerOnly: boolean
}

const panes: PaneInfo[] = [
  {
    id: 'backups',
    title: 'Backups',
    icon: <Archive />,
    summary:
      'Database backups, Postgres WAL and bucket contents are encrypted on this server and copied off-site, so they survive the loss of the machine.',
    ownerOnly: true,
  },
  {
    id: 'github',
    title: 'GitHub',
    icon: <GitBranch />,
    summary: 'Build private repositories and deploy on every push, through a GitHub App that belongs to you.',
    ownerOnly: true,
  },
  {
    id: 'notifications',
    title: 'Notifications',
    icon: <Bell />,
    summary: 'Where Servera tells you about failed deploys, crashes, offline servers and full disks.',
    ownerOnly: true,
  },
  {
    id: 'tokens',
    title: 'API Tokens',
    icon: <KeyRound />,
    summary: 'Tokens for the CLI, CI and AI agents, limited to the projects and role you choose.',
    ownerOnly: false,
  },
]

/** macOS System Settings: a list of panes, and grouped content for the selected one. */
export function SettingsPage() {
  const me = useQuery(meQuery)
  const isOwner = me.data?.workspaces.some((w) => w.role === 'owner') ?? false
  const visible = panes.filter((p) => isOwner || !p.ownerOnly)
  const fromHash = () => (window.location.hash.slice(1) as Pane) || visible[0]?.id || 'tokens'
  const [pane, setPane] = useState<Pane>(fromHash)
  useEffect(() => {
    const onHash = () => setPane(fromHash())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  })
  const current = visible.find((p) => p.id === pane) ?? visible[0]

  return (
    <div className="flex h-full">
      <nav aria-label="Settings" className="w-[220px] shrink-0 overflow-y-auto border-r border-border px-2.5 pt-8">
        <h1 className="mb-3 px-2 text-[22px] font-bold">Settings</h1>
        <ul className="flex flex-col gap-0.5">
          {visible.map((p) => (
            <li key={p.id}>
              <a
                href={`#${p.id}`}
                aria-current={p.id === current?.id ? 'page' : undefined}
                className={cn(
                  'flex h-[30px] items-center gap-2.5 rounded-[7px] px-2 text-[13px] transition-colors',
                  p.id === current?.id ? 'bg-accent text-accent-fg' : 'text-fg hover:bg-surface-2',
                )}
              >
                <span
                  aria-hidden
                  className={cn(
                    'flex size-[22px] items-center justify-center rounded-[6px] [&>svg]:size-3.5',
                    p.id === current?.id ? 'bg-accent-fg/15 text-accent-fg' : 'bg-fg text-bg',
                  )}
                >
                  {p.icon}
                </span>
                {p.title}
              </a>
            </li>
          ))}
        </ul>
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        {current ? (
          <div key={current.id} className="mx-auto max-w-[720px] px-10 pt-8 pb-16 animate-rise">
            <header className="mb-8">
              <h2 className="text-[22px] font-bold">{current.title}</h2>
              <p className="mt-1.5 max-w-xl text-[13px] leading-relaxed text-fg-muted">{current.summary}</p>
            </header>
            {/* The sections carry their own headings for screen readers; the pane title says it already. */}
            <div className="[&>section>div:first-child>h2]:sr-only [&>div>section>div:first-child>h2]:sr-only">
              {current.id === 'backups' && (
                <div className="flex flex-col gap-6">
                  <RecoveryKeyCard />
                  <BackupTargetSection />
                  <ControlPlaneBackupsCard />
                </div>
              )}
              {current.id === 'github' && <GitHubSection />}
              {current.id === 'notifications' && <NotificationsSection />}
              {current.id === 'tokens' && <ApiTokensSection />}
            </div>
          </div>
        ) : (
          <EmptyState
            icon={<ShieldAlert />}
            title="Owners only"
            description="Ask an owner of this Servera installation to manage backups, GitHub and notifications."
          />
        )}
      </div>
    </div>
  )
}
