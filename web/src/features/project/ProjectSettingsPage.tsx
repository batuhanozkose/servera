import { useNavigate } from '@tanstack/react-router'
import { Layers, Settings2, SlidersHorizontal, Webhook } from 'lucide-react'
import type { ReactNode } from 'react'
import { projectSettingsRoute, type ProjectSection } from '@/app/router'
import { ErrorState } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { useProject } from '@/lib/queries'
import { DangerZone, GeneralSettings, SharedVariablesSettings } from './ProjectSettingsDialog'
import { WebhooksSettings } from './WebhooksSettings'

const sections: Record<ProjectSection, { title: string; summary: string }> = {
  general: { title: 'General', summary: 'The project’s name and description, as everyone in the workspace sees them.' },
  variables: {
    title: 'Shared Variables',
    summary: 'Values every service in this environment can use, like an API key that several services need.',
  },
  environments: {
    title: 'Environments',
    summary: 'Separate copies of the project, each with its own variables, databases, buckets and domains.',
  },
  webhooks: { title: 'Webhooks', summary: 'Tell other systems when this project deploys, crashes or recovers.' },
  danger: { title: 'Delete Project', summary: 'Remove the project, its services and their data.' },
}

/** One page per settings section; the sidebar is the table of contents. */
export function ProjectSettingsPage() {
  const { projectId } = projectSettingsRoute.useParams()
  const search = projectSettingsRoute.useSearch()
  const navigate = useNavigate()
  const project = useProject(projectId)
  const section = search.section ?? 'general'
  const info = sections[section]
  const environments = project.data?.environments ?? []
  const env =
    environments.find((e) => e.id === search.env) ??
    environments.find((e) => e.slug === 'production') ??
    environments[0]

  let body: ReactNode = <SkeletonRows rows={4} />
  if (project.isError)
    body = <ErrorState message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
  else if (project.data && env) {
    const p = project.data.project
    body = {
      general: (
        <div className="flex flex-col gap-14">
          <GeneralSettings project={p} />
          <DangerZone project={p} onDeleted={() => void navigate({ to: '/' })} />
        </div>
      ),
      variables: <SharedVariablesSettings projectId={p.id} environment={env} />,
      environments: (
        <ul className="divide-y divide-border overflow-hidden rounded-[14px] bg-surface-2/60">
          {environments.map((e) => (
            <li key={e.id} className="flex min-h-[52px] items-center justify-between px-4 text-[14px]">
              <span className="font-medium">
                {e.name}
                {e.id === env.id && <span className="ml-2 text-[12px] font-normal text-fg-muted">Showing now</span>}
              </span>
              <span className="text-[13px] text-fg-muted">Created {relativeTime(e.createdAt)}</span>
            </li>
          ))}
        </ul>
      ),
      webhooks: <WebhooksSettings projectId={p.id} />,
      danger: <DangerZone project={p} onDeleted={() => void navigate({ to: '/' })} />,
    }[section]
  }

  const nav: Array<{ id: ProjectSection; label: string; icon: ReactNode }> = [
    { id: 'general', label: 'General', icon: <Settings2 /> },
    { id: 'variables', label: 'Shared Variables', icon: <SlidersHorizontal /> },
    { id: 'environments', label: 'Environments', icon: <Layers /> },
    { id: 'webhooks', label: 'Webhooks', icon: <Webhook /> },
  ]
  const current = section === 'danger' ? 'general' : section

  return (
    <div className="flex h-full">
      {/* The settings' own table of contents, as in System Settings. */}
      <nav
        aria-label="Project settings"
        className="flex w-56 shrink-0 flex-col gap-0.5 border-r border-border p-3 pt-6"
      >
        <h2 className="px-2.5 pb-2 text-[12px] font-semibold text-fg-subtle">Settings</h2>
        {nav.map((n) => (
          <button
            key={n.id}
            type="button"
            aria-current={current === n.id ? 'page' : undefined}
            onClick={() =>
              void navigate({
                to: '/projects/$projectId/settings',
                params: { projectId },
                search: { env: search.env, section: n.id },
              })
            }
            className={cn(
              'flex h-9 items-center gap-2.5 rounded-[9px] px-2.5 text-left text-[13.5px] transition-colors [&>svg]:size-4',
              current === n.id
                ? 'bg-surface-2 font-medium text-fg'
                : 'text-fg-muted hover:bg-surface-2/60 hover:text-fg',
            )}
          >
            {n.icon}
            {n.label}
          </button>
        ))}
      </nav>
      <div className="h-full min-w-0 flex-1 overflow-y-auto">
        <div key={section} className="mx-auto max-w-[760px] px-12 pt-14 pb-20 animate-rise">
          <h1 className="text-[34px] leading-tight font-bold">{info.title}</h1>
          <p className="mt-2 max-w-xl text-[15px] leading-relaxed text-fg-muted">{info.summary}</p>
          {section === 'variables' && env && (
            <p className="mt-1 text-[13px] text-fg-subtle">Environment: {env.name}. Switch it in the top bar.</p>
          )}
          <div className="mt-10">{body}</div>
        </div>
      </div>
    </div>
  )
}
