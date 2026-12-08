import { Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { ChevronLeft, Layers, Network, Settings, SlidersHorizontal, Webhook } from 'lucide-react'
import type { ReactNode } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { StatusDot } from '@/components/ui/Badge'
import { EnvironmentSwitcher } from '@/features/project/EnvironmentSwitcher'
import { cn } from '@/lib/cn'
import { projectState } from '@/lib/projectState'
import { useCanvas, useProject, useProjects } from '@/lib/queries'
import { pendingChanges } from '@/lib/pending'
import { serviceStatusInfo } from '@/lib/status'

/**
 * Inside a project, the sidebar is the project's own navigation (experience.md): back to all
 * projects, the environment, the project's places, and its services with their state.
 */
export function ProjectSidebar({ projectId }: { projectId: string }) {
  const navigate = useNavigate()
  const location = useRouterState({ select: (s) => s.location })
  const search = location.search as { env?: string; service?: string; section?: string }
  const project = useProject(projectId)
  const listItem = useProjects().data?.find((p) => p.id === projectId)
  const environments = project.data?.environments ?? []
  const env =
    environments.find((e) => e.id === search.env) ?? environments.find((e) => e.slug === 'production') ?? environments[0]
  const canvas = useCanvas(projectId, env?.id)
  const onSettings = location.pathname.endsWith('/settings')
  const section = onSettings ? (search.section ?? 'general') : null
  const state = listItem ? projectState(listItem) : null
  const name = project.data?.project.name ?? listItem?.name ?? ''

  const go = (to: 'canvas' | 'general' | 'variables' | 'environments' | 'webhooks') => {
    if (to === 'canvas') {
      void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: env?.id } })
    } else {
      void navigate({ to: '/projects/$projectId/settings', params: { projectId }, search: { env: env?.id, section: to } })
    }
  }

  return (
    <>
      <div className="px-2.5">
        <Link
          to="/"
          className="flex h-[30px] items-center gap-1 rounded-[7px] px-1.5 text-[13px] text-fg-muted transition-colors hover:bg-surface-3/70 hover:text-fg"
        >
          <ChevronLeft className="size-4" />
          All Projects
        </Link>
      </div>

      <div className="mt-4 px-4">
        <div className="flex items-center gap-3">
          <span
            aria-hidden
            className="flex size-10 shrink-0 items-center justify-center rounded-[11px] bg-fg text-[16px] font-semibold text-bg"
          >
            {name.slice(0, 1).toUpperCase()}
          </span>
          <div className="min-w-0">
            <h2 className="truncate text-[15px] font-semibold">{name}</h2>
            {state && (
              <p className="mt-0.5 flex items-center gap-1.5 text-[12px] text-fg-muted">
                <StatusDot info={state} className="size-1.5 [&>span]:size-1.5" />
                {state.label}
              </p>
            )}
          </div>
        </div>
        {env && (
          <div className="mt-4 [&>button]:w-full [&>button]:justify-between">
            <EnvironmentSwitcher
              projectId={projectId}
              environments={environments}
              current={env}
              onSelect={(id) =>
                void navigate({
                  to: onSettings ? '/projects/$projectId/settings' : '/projects/$projectId',
                  params: { projectId },
                  search: onSettings ? { env: id, section: search.section as 'general' | undefined } : { env: id },
                })
              }
            />
          </div>
        )}
      </div>

      <nav aria-label="Project" className="mt-5 flex flex-col gap-0.5 px-2.5">
        <NavItem icon={<Network />} active={!onSettings} onClick={() => go('canvas')}>
          Architecture
        </NavItem>
        <NavItem icon={<SlidersHorizontal />} active={section === 'variables'} onClick={() => go('variables')}>
          Shared Variables
        </NavItem>
        <NavItem icon={<Layers />} active={section === 'environments'} onClick={() => go('environments')}>
          Environments
        </NavItem>
        <NavItem icon={<Webhook />} active={section === 'webhooks'} onClick={() => go('webhooks')}>
          Webhooks
        </NavItem>
        <NavItem icon={<Settings />} active={section === 'general' || section === 'danger'} onClick={() => go('general')}>
          Settings
        </NavItem>
      </nav>

      <div className="mt-6 px-[18px] pb-1">
        <h3 className="text-[11px] font-semibold text-fg-subtle">Services</h3>
      </div>
      <ul className="min-h-0 flex-1 overflow-y-auto px-2.5 pb-3">
        {canvas.data?.services.map((s) => {
          const st = serviceStatusInfo(s.deployment)
          const pending = pendingChanges(s)
          const active = !onSettings && search.service === s.service.id
          return (
            <li key={s.service.id}>
              <button
                type="button"
                onClick={() =>
                  void navigate({
                    to: '/projects/$projectId',
                    params: { projectId },
                    search: { env: env?.id, service: s.service.id, tab: 'overview' },
                  })
                }
                className={cn(
                  'flex h-[34px] w-full items-center gap-2.5 rounded-[8px] px-2 text-left text-[13px] transition-colors',
                  active ? 'bg-surface-3 text-fg' : 'text-fg hover:bg-surface-3/60',
                )}
              >
                <ServiceIcon service={s.service} source={s.config.source} size="sm" />
                <span className="min-w-0 flex-1 truncate">{s.service.name}</span>
                {pending.any && !st.busy && (
                  <span
                    title={pending.label}
                    className="rounded-full bg-change-soft px-1.5 py-px text-[10.5px] font-semibold text-change"
                  >
                    Changed
                  </span>
                )}
                <StatusDot info={st} className="size-[7px] [&>span]:size-[7px]" />
                <span className="sr-only">
                  {st.label}
                  {pending.any ? `, ${pending.label.toLowerCase()}` : ''}
                </span>
              </button>
            </li>
          )
        })}
        {canvas.data?.services.length === 0 && <li className="px-2 text-[12px] text-fg-subtle">No services yet</li>}
      </ul>
    </>
  )
}

function NavItem({
  icon,
  active,
  onClick,
  children,
}: {
  icon: ReactNode
  active: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'flex h-[32px] items-center gap-2.5 rounded-[8px] px-2 text-left text-[13px] transition-colors [&>svg]:size-4',
        active ? 'bg-accent text-accent-fg [&>svg]:text-accent-fg' : 'text-fg hover:bg-surface-3/70 [&>svg]:text-fg-muted',
      )}
    >
      {icon}
      {children}
    </button>
  )
}
