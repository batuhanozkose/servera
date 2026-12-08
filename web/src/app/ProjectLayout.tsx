import { useState } from 'react'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { Activity, Bell, ChartNoAxesColumn, ChevronRight, Network, ScrollText, Settings, TriangleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { StatusDot } from '@/components/ui/Badge'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { Tooltip } from '@/components/ui/Tooltip'
import { attentionPlace, useOpenAttention } from '@/features/service/openAttention'
import { cn } from '@/lib/cn'
import { pluralize, relativeTime } from '@/lib/format'
import { useCanvas, useProject } from '@/lib/queries'
import { deploymentStatusInfo } from '@/lib/status'
import { triggerName } from '@/lib/triggers'
import { AccountMenu } from './AppShell'
import { Logo } from './Logo'
import { EnvironmentPicker, ProjectPicker } from './ProjectPickers'

type Place = 'architecture' | 'observability' | 'logs' | 'settings'

/**
 * Inside a project (experience.md, "Project"): a top bar names the project and environment
 * (both switchable), a rail of icons leads to the project's places, and the place itself sits
 * in a framed panel, clearly apart from the chrome around it.
 */
export function ProjectLayout({
  projectId,
  onNewProject,
  onShortcuts,
}: {
  projectId: string
  onNewProject: () => void
  onShortcuts: () => void
}) {
  const location = useRouterState({ select: (s) => s.location })
  const search = location.search as { env?: string }
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env =
    environments.find((e) => e.id === search.env) ??
    environments.find((e) => e.slug === 'production') ??
    environments[0]
  const name = project.data?.project.name ?? ''
  const rest = location.pathname.split('/')[3]
  const place: Place = rest === 'observability' || rest === 'logs' || rest === 'settings' ? rest : 'architecture'

  return (
    <div className="flex h-full min-w-[960px] flex-col bg-bg-subtle">
      <header className="flex h-14 shrink-0 items-center gap-1 pr-4 pl-3">
        <Link
          to="/"
          aria-label="All projects"
          className="flex size-9 items-center justify-center rounded-[10px] hover:bg-surface-2"
        >
          <Logo withText={false} />
        </Link>
        <span aria-hidden className="mx-2 h-5 w-px bg-border-strong" />
        {name && <ProjectPicker projectId={projectId} name={name} onNewProject={onNewProject} />}
        <span aria-hidden className="mx-0.5 text-[18px] font-light text-fg-subtle">
          /
        </span>
        {env && <EnvironmentPicker projectId={projectId} environments={environments} current={env} />}
        <div className="ml-auto flex items-center gap-1">
          {env && <AttentionButton projectId={projectId} envId={env.id} />}
          {env && <ActivityButton projectId={projectId} envId={env.id} />}
          <NotificationsButton projectId={projectId} envId={env?.id} />
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        <nav aria-label="Project" className="flex w-[60px] shrink-0 flex-col items-center gap-1.5 pt-1 pb-3">
          <RailLink
            projectId={projectId}
            env={env?.id}
            to="architecture"
            active={place === 'architecture'}
            label="Architecture"
            icon={<Network />}
          />
          <RailLink
            projectId={projectId}
            env={env?.id}
            to="observability"
            active={place === 'observability'}
            label="Observability"
            icon={<ChartNoAxesColumn />}
          />
          <RailLink
            projectId={projectId}
            env={env?.id}
            to="logs"
            active={place === 'logs'}
            label="Logs"
            icon={<ScrollText />}
          />
          <RailLink
            projectId={projectId}
            env={env?.id}
            to="settings"
            active={place === 'settings'}
            label="Settings"
            icon={<Settings />}
          />
          <div className="mt-auto">
            <AccountMenu compact onShortcuts={onShortcuts} />
          </div>
        </nav>
        <main
          id="main"
          className="relative mr-2 mb-2 min-w-0 flex-1 overflow-hidden rounded-[16px] border border-border bg-bg shadow-[0_1px_0_rgb(0_0_0/0.02)]"
        >
          <Outlet />
        </main>
      </div>
    </div>
  )
}

function RailLink({
  projectId,
  env,
  to,
  active,
  label,
  icon,
}: {
  projectId: string
  env?: string
  to: Place
  active: boolean
  label: string
  icon: ReactNode
}) {
  const className = cn(
    'flex size-10 items-center justify-center rounded-[11px] transition-colors [&>svg]:size-[19px] [&>svg]:stroke-[1.75]',
    active ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:bg-surface-2 hover:text-fg',
  )
  const search = { env }
  const link =
    to === 'architecture' ? (
      <Link
        to="/projects/$projectId"
        params={{ projectId }}
        search={search}
        aria-label={label}
        aria-current={active ? 'page' : undefined}
        className={className}
      >
        {icon}
      </Link>
    ) : to === 'settings' ? (
      <Link
        to="/projects/$projectId/settings"
        params={{ projectId }}
        search={search}
        aria-label={label}
        aria-current={active ? 'page' : undefined}
        className={className}
      >
        {icon}
      </Link>
    ) : to === 'logs' ? (
      <Link
        to="/projects/$projectId/logs"
        params={{ projectId }}
        search={search}
        aria-label={label}
        aria-current={active ? 'page' : undefined}
        className={className}
      >
        {icon}
      </Link>
    ) : (
      <Link
        to="/projects/$projectId/observability"
        params={{ projectId }}
        search={search}
        aria-label={label}
        aria-current={active ? 'page' : undefined}
        className={className}
      >
        {icon}
      </Link>
    )
  return (
    <Tooltip content={label} side="right">
      {link}
    </Tooltip>
  )
}

const iconButton =
  'flex size-9 items-center justify-center rounded-[10px] text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg [&>svg]:size-[18px] [&>svg]:stroke-[1.75]'

/** What happened lately in this environment: each service's latest deployment, newest first. */
/**
 * What in this environment works but needs a person, across its services (experience.md,
 * "Attention"). Only there when there is something: an amber triangle with the count.
 */
function AttentionButton({ projectId, envId }: { projectId: string; envId: string }) {
  const canvas = useCanvas(projectId, envId)
  const open = useOpenAttention(projectId)
  const [shown, setShown] = useState(false)
  const groups = (canvas.data?.services ?? []).filter((s) => (s.attention?.length ?? 0) > 0)
  const count = groups.reduce((n, s) => n + s.attention.length, 0)
  if (count === 0) return null
  const label = `${pluralize(count, 'item')} need attention`
  return (
    <PopoverRoot open={shown} onOpenChange={setShown}>
      <Tooltip content={label} side="bottom">
        <PopoverTrigger aria-label={label} className={cn(iconButton, 'w-auto gap-1 px-2.5 text-warning hover:text-warning')}>
          <TriangleAlert />
          <span className="text-[13px] font-semibold tabular-nums">{count}</span>
        </PopoverTrigger>
      </Tooltip>
      <PopoverContent align="end" className="w-96">
        <h2 className="border-b border-border px-4 py-3 text-[13px] font-semibold">Needs Attention</h2>
        <div className="max-h-[28rem] overflow-y-auto p-1.5">
          {groups.map((g) => (
            <div key={g.service.id} className="pb-1">
              <p className="px-2.5 pt-2 pb-1 text-[11.5px] font-semibold text-fg-subtle">{g.service.name}</p>
              <ul>
                {g.attention.map((a) => (
                  <li key={a.kind + a.title}>
                    <button
                      type="button"
                      onClick={() => {
                        setShown(false)
                        open(g.service.id, a)
                      }}
                      className="group flex w-full items-start gap-3 rounded-[8px] px-2.5 py-2 text-left hover:bg-surface-2"
                    >
                      <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-warning" aria-hidden />
                      <span className="min-w-0 flex-1 text-[13px]">
                        <span className="block font-medium break-words">{a.title}</span>
                        {a.detail && <span className="mt-0.5 block text-[12px] leading-snug text-fg-muted">{a.detail}</span>}
                      </span>
                      <span className="mt-0.5 flex shrink-0 items-center text-[12px] text-fg-subtle group-hover:text-fg">
                        {attentionPlace(a)}
                        <ChevronRight className="size-3.5" aria-hidden />
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </PopoverContent>
    </PopoverRoot>
  )
}

function ActivityButton({ projectId, envId }: { projectId: string; envId: string }) {
  const canvas = useCanvas(projectId, envId)
  const items = (canvas.data?.services ?? [])
    .filter((s) => s.deployment)
    .map((s) => ({ name: s.service.name, d: s.deployment! }))
    .sort((a, b) => b.d.createdAt.localeCompare(a.d.createdAt))
    .slice(0, 12)
  return (
    <PopoverRoot>
      <Tooltip content="Activity" side="bottom">
        <PopoverTrigger aria-label="Activity" className={iconButton}>
          <Activity />
        </PopoverTrigger>
      </Tooltip>
      <PopoverContent align="end" className="w-80">
        <h2 className="border-b border-border px-4 py-3 text-[13px] font-semibold">Activity</h2>
        {items.length === 0 ? (
          <p className="px-4 py-8 text-center text-[13px] text-fg-muted">Nothing has happened here yet.</p>
        ) : (
          <ul className="max-h-96 overflow-y-auto p-1.5">
            {items.map(({ name, d }) => {
              const info = deploymentStatusInfo(d.status)
              return (
                <li key={d.id} className="flex items-start gap-3 rounded-[8px] px-2.5 py-2">
                  <StatusDot info={info} className="mt-1.5" />
                  <div className="min-w-0 flex-1 text-[13px]">
                    <p className="truncate">
                      <span className="font-medium">{name}</span>{' '}
                      <span className="text-fg-muted">{info.label.toLowerCase()}</span>
                    </p>
                    <p className="mt-0.5 text-[12px] text-fg-subtle">
                      <span className="first-letter:uppercase">{triggerName(d.trigger)}</span> ·{' '}
                      {relativeTime(d.createdAt)}
                    </p>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </PopoverContent>
    </PopoverRoot>
  )
}

/** Alerts go out through the project's webhooks; this says so until an inbox exists. */
function NotificationsButton({ projectId, envId }: { projectId: string; envId?: string }) {
  return (
    <PopoverRoot>
      <Tooltip content="Notifications" side="bottom">
        <PopoverTrigger aria-label="Notifications" className={iconButton}>
          <Bell />
        </PopoverTrigger>
      </Tooltip>
      <PopoverContent align="end" className="w-80">
        <h2 className="border-b border-border px-4 py-3 text-[13px] font-semibold">Notifications</h2>
        <div className="px-4 py-6 text-center text-[13px] leading-relaxed text-fg-muted">
          <p>Deploys, crashes and recoveries are sent through this project’s webhooks.</p>
          <Link
            to="/projects/$projectId/settings"
            params={{ projectId }}
            search={{ env: envId, section: 'webhooks' }}
            className="mt-3 inline-block font-medium text-fg hover:underline"
          >
            Set up webhooks
          </Link>
        </div>
      </PopoverContent>
    </PopoverRoot>
  )
}
