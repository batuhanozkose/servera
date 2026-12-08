import { Link } from '@tanstack/react-router'
import { ArrowRight, Download, Plus } from 'lucide-react'
import { useState } from 'react'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { pluralize, relativeTime } from '@/lib/format'
import { projectState } from '@/lib/projectState'
import { deploymentStatusInfo } from '@/lib/status'
import { ServiceIcon } from '@/components/ServiceIcon'
import { useProjects } from '@/lib/queries'
import type { ProjectListItem, SourceConfig } from '@/lib/types'
import { ImportRailwayDialog } from './ImportRailwayDialog'
import { NewProjectDialog } from './NewProjectDialog'

/**
 * Overview: answers "is everything fine?" in one look (experience.md). Projects that need
 * attention come first; the sentence at the top summarises them all.
 */
export function ProjectsPage() {
  const projects = useProjects()
  const [newOpen, setNewOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)

  const list = [...(projects.data ?? [])].sort(
    (a, b) => rank(b) - rank(a) || new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
  )

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1180px] px-12 pt-14 pb-20">
        <header className="mb-12 flex items-end justify-between gap-6">
          <div>
            <h1 className="text-[34px] leading-tight font-bold">Overview</h1>
            <p className="mt-1.5 text-[17px] text-fg-muted">{projects.data ? summary(projects.data) : ' '}</p>
          </div>
          {projects.data && projects.data.length > 0 && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setNewOpen(true)}>
              New Project
            </Button>
          )}
        </header>

        {projects.isPending ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(320px,1fr))] gap-5" role="status" aria-label="Loading projects">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[232px] rounded-[22px]" />
            ))}
          </div>
        ) : projects.isError ? (
          <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
        ) : list.length === 0 ? (
          <FirstRun onNew={() => setNewOpen(true)} onImport={() => setImportOpen(true)} />
        ) : (
          <ul className="grid grid-cols-[repeat(auto-fill,minmax(320px,1fr))] gap-5">
            {list.map((p, i) => (
              <li key={p.id} className="animate-rise" style={{ animationDelay: `${Math.min(i, 12) * 18}ms`, animationFillMode: 'both' }}>
                <ProjectTile project={p} />
              </li>
            ))}
          </ul>
        )}
      </div>
      <NewProjectDialog open={newOpen} onOpenChange={setNewOpen} />
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </div>
  )
}

function ProjectTile({ project: p }: { project: ProjectListItem }) {
  const state = projectState(p)
  const services = p.preview ?? []
  const shown = services.slice(0, 4)
  const latest = services
    .filter((s) => s.at)
    .sort((a, b) => new Date(b.at as string).getTime() - new Date(a.at as string).getTime())[0]
  return (
    <Link
      to="/projects/$projectId"
      params={{ projectId: p.id }}
      search={{}}
      className="group flex h-[232px] flex-col rounded-[22px] bg-surface-2/50 p-6 transition-[background-color,transform,box-shadow] duration-300 ease-out hover:-translate-y-0.5 hover:bg-surface-2 hover:shadow-[0_20px_50px_-24px_rgb(0_0_0/0.35)] active:scale-[0.99]"
    >
      <div className="flex items-center gap-3.5">
        <span
          aria-hidden
          className="flex size-11 shrink-0 items-center justify-center rounded-[12px] bg-fg text-[17px] font-semibold text-bg"
        >
          {p.name.slice(0, 1).toUpperCase()}
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[17px] leading-tight font-semibold">{p.name}</h2>
          <p className="mt-1 flex items-center gap-1.5 text-[13px]">
            <StatusDot info={state} className="size-[7px] [&>span]:size-[7px]" />
            <span className={state.tone === 'danger' ? 'font-medium text-danger' : 'text-fg-muted'}>{state.label}</span>
          </p>
        </div>
        <ArrowRight className="size-4 shrink-0 text-fg-subtle opacity-0 transition-opacity group-hover:opacity-100" aria-hidden />
      </div>

      <ul className="mt-6 flex flex-wrap gap-2">
        {shown.map((s) => (
          <li
            key={s.name}
            className="inline-flex h-8 max-w-[150px] items-center gap-2 rounded-full bg-surface pr-3 pl-1 text-[12.5px] shadow-[0_0_0_0.5px_var(--border-strong)]"
          >
            <ServiceIcon
              service={{ kind: s.kind, template: s.template, icon: s.template }}
              source={{ type: s.sourceType } as SourceConfig}
              size="sm"
              className="rounded-full"
            />
            <span className="truncate">{s.name}</span>
            <StatusDot info={deploymentStatusInfo(s.status || null)} className="size-1.5 shrink-0 [&>span]:size-1.5" />
          </li>
        ))}
        {services.length > shown.length && (
          <li className="inline-flex h-8 items-center rounded-full px-2 text-[12.5px] text-fg-muted">
            +{services.length - shown.length}
          </li>
        )}
        {services.length === 0 && <li className="text-[13px] text-fg-subtle">No services yet</li>}
      </ul>

      <p className="mt-auto truncate text-[12.5px] text-fg-subtle">
        {latest ? (
          <>
            <span className="text-fg-muted">{latest.name}</span> {activityVerb(latest.status)} ·{' '}
            {relativeTime(latest.at ?? null)}
          </>
        ) : (
          <>Created {relativeTime(p.createdAt)}</>
        )}
      </p>
    </Link>
  )
}

function activityVerb(status: string): string {
  switch (status) {
    case 'active':
      return 'deployed'
    case 'failed':
      return 'failed to deploy'
    case 'crashed':
      return 'crashed'
    case 'queued':
    case 'building':
    case 'deploying':
      return 'is deploying'
    case 'removed':
      return 'stopped'
    default:
      return 'changed'
  }
}

/** An empty installation shows the first step, with every way in (experience.md, "First run"). */
function FirstRun({ onNew, onImport }: { onNew: () => void; onImport: () => void }) {
  return (
    <div className="mx-auto mt-6 max-w-[620px] text-center animate-rise">
      <h2 className="text-[22px] font-semibold">Put your first app online</h2>
      <p className="mx-auto mt-2 max-w-md text-[15px] leading-relaxed text-fg-muted">
        A project holds an app and everything it needs: databases, buckets, domains and environments.
      </p>
      <div className="mt-8 grid grid-cols-2 gap-4 text-left">
        <button
          type="button"
          onClick={onNew}
          className="rounded-[14px] bg-surface-2/60 p-5 transition-colors hover:bg-surface-2"
        >
          <Plus className="size-5" aria-hidden />
          <h3 className="mt-3 text-[15px] font-semibold">New Project</h3>
          <p className="mt-1 text-[13px] text-fg-muted">Deploy a GitHub repository, a container image or a database.</p>
        </button>
        <button
          type="button"
          onClick={onImport}
          className="rounded-[14px] bg-surface-2/60 p-5 transition-colors hover:bg-surface-2"
        >
          <Download className="size-5" aria-hidden />
          <h3 className="mt-3 text-[15px] font-semibold">Import from Railway</h3>
          <p className="mt-1 text-[13px] text-fg-muted">Bring a whole project over, with its variables, domains and data.</p>
        </button>
      </div>
    </div>
  )
}

function rank(p: ProjectListItem): number {
  return p.failing > 0 ? 2 : p.deploying > 0 ? 1 : 0
}

/** One sentence for the whole installation. */
function summary(ps: ProjectListItem[]): string {
  if (ps.length === 0) return 'Nothing is running yet.'
  const attention = ps.filter((p) => p.failing > 0).length
  const deploying = ps.filter((p) => p.deploying > 0).length
  if (attention > 0) return `${pluralize(attention, 'project')} ${attention === 1 ? 'needs' : 'need'} attention.`
  if (deploying > 0) return `${pluralize(deploying, 'project')} deploying. Nothing needs attention.`
  const running = ps.filter((p) => p.running > 0).length
  if (running === ps.length) return ps.length === 1 ? 'Your project is running.' : `All ${ps.length} projects are running.`
  return `${running} of ${ps.length} projects running. Nothing needs attention.`
}
