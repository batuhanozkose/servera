import { Link } from '@tanstack/react-router'
import { ArrowUpDown, Check, ChevronDown, Download, LayoutGrid, List, Plus, Search, Star } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Kbd } from '@/components/ui/Kbd'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFavorites } from '@/lib/favorites'
import { relativeTime } from '@/lib/format'
import { isTypingTarget } from '@/lib/platform'
import { useProjects } from '@/lib/queries'
import type { EnvironmentSummary, ProjectListItem, SourceConfig } from '@/lib/types'
import { ImportRailwayDialog } from './ImportRailwayDialog'
import { NewProjectDialog } from './NewProjectDialog'

type Sort = 'activity' | 'name' | 'created'
type View = 'grid' | 'list'
const SORTS: Record<Sort, string> = { activity: 'Recent Activity', name: 'Name', created: 'Date Created' }

function usePref<T extends string>(key: string, initial: T): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => (localStorage.getItem(key) as T | null) ?? initial)
  return [v, (next: T) => (localStorage.setItem(key, next), setV(next))]
}

/** The latest thing that happened in a project: its newest deployment, else its last edit. */
function lastActivity(p: ProjectListItem): number {
  const at = (p.preview ?? []).reduce((m, s) => Math.max(m, s.at ? new Date(s.at).getTime() : 0), 0)
  return Math.max(at, new Date(p.updatedAt).getTime())
}

/**
 * Projects (experience.md, "Projects"): every project as a card with a glance at what it runs and
 * whether its services are online, starred ones first, searchable and sortable; or as a list.
 */
export function ProjectsPage() {
  const projects = useProjects()
  const favorites = useFavorites()
  const [newOpen, setNewOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [onlyAttention, setOnlyAttention] = useState(false)
  const [sort, setSort] = usePref<Sort>('servera.projects.sort', 'activity')
  const [view, setView] = usePref<View>('servera.projects.view', 'grid')
  const search = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || isTypingTarget(e.target)) return
      e.preventDefault()
      search.current?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const all = useMemo(() => projects.data ?? [], [projects.data])
  const starredIds = favorites.ids
  const attention = all.filter((p) => p.failing > 0).length
  const list = useMemo(() => {
    const q = query.trim().toLowerCase()
    const rows = all.filter(
      (p) =>
        (!onlyAttention || p.failing > 0) &&
        (!q || p.name.toLowerCase().includes(q) || p.description.toLowerCase().includes(q) || (p.preview ?? []).some((s) => s.name.toLowerCase().includes(q))),
    )
    const by: Record<Sort, (a: ProjectListItem, b: ProjectListItem) => number> = {
      activity: (a, b) => lastActivity(b) - lastActivity(a),
      name: (a, b) => a.name.localeCompare(b.name),
      created: (a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime(),
    }
    // Starred projects lead, in the chosen order.
    return rows.sort((a, b) => Number(starredIds.includes(b.id)) - Number(starredIds.includes(a.id)) || by[sort](a, b))
  }, [all, query, onlyAttention, sort, starredIds])

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1120px] px-10 pt-12 pb-20">
        <header className="flex items-center gap-4">
          <h1 className="flex-1 text-[28px] leading-tight font-bold tracking-tight">Projects</h1>
          {all.length > 0 && (
            <>
              <div className="relative w-64">
                <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
                <input
                  ref={search}
                  aria-label="Search projects"
                  placeholder="Search projects"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Escape') {
                      setQuery('')
                      e.currentTarget.blur()
                    }
                  }}
                  className="h-9 w-full rounded-[10px] bg-[var(--field)] pr-9 pl-8.5 text-[13px] shadow-[inset_0_0_0_1px_var(--border-strong)] outline-none placeholder:text-fg-subtle focus:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)]"
                />
                {!query && <Kbd className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2">/</Kbd>}
              </div>
              <MenuRoot>
                <MenuTrigger asChild>
                  <Button variant="primary" icon={<Plus className="size-4" />}>
                    New
                  </Button>
                </MenuTrigger>
                <MenuContent align="end">
                  <MenuItem icon={<Plus />} onSelect={() => setNewOpen(true)}>
                    New Project…
                  </MenuItem>
                  <MenuItem icon={<Download />} onSelect={() => setImportOpen(true)}>
                    Import from Railway…
                  </MenuItem>
                </MenuContent>
              </MenuRoot>
            </>
          )}
        </header>

        {all.length > 0 && (
          <div className="mt-6 mb-5 flex items-center gap-2 text-[13px]">
            <span className="font-medium">{all.length === 1 ? '1 project' : `${all.length} projects`}</span>
            {attention > 0 && (
              <button
                type="button"
                aria-pressed={onlyAttention}
                onClick={() => setOnlyAttention((v) => !v)}
                className={cn(
                  'inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-[12.5px] font-medium transition-colors',
                  onlyAttention ? 'bg-danger text-white' : 'bg-danger-soft text-danger hover:bg-danger-soft/70',
                )}
              >
                <span className={cn('size-1.5 rounded-full', onlyAttention ? 'bg-white' : 'bg-danger')} />
                {attention} need{attention === 1 ? 's' : ''} attention
              </button>
            )}
            <span aria-hidden className="mx-1 h-4 w-px bg-border-strong" />
            <MenuRoot>
              <MenuTrigger className="inline-flex h-7 items-center gap-1.5 rounded-[8px] px-2 text-fg-muted hover:bg-surface-2 hover:text-fg">
                <ArrowUpDown className="size-3.5" />
                {SORTS[sort]}
                <ChevronDown className="size-3.5" />
              </MenuTrigger>
              <MenuContent align="start">
                {(Object.keys(SORTS) as Sort[]).map((k) => (
                  <MenuItem key={k} onSelect={() => setSort(k)}>
                    <span className="flex-1">{SORTS[k]}</span>
                    {sort === k && <Check className="size-3.5" />}
                  </MenuItem>
                ))}
              </MenuContent>
            </MenuRoot>
            <div className="ml-auto flex h-8 items-center rounded-[10px] bg-surface-2 p-0.5" role="radiogroup" aria-label="View">
              {(
                [
                  ['grid', <LayoutGrid key="g" className="size-4" />, 'Grid'],
                  ['list', <List key="l" className="size-4" />, 'List'],
                ] as const
              ).map(([id, icon, label]) => (
                <button
                  key={id}
                  type="button"
                  role="radio"
                  aria-checked={view === id}
                  aria-label={label}
                  title={label}
                  onClick={() => setView(id)}
                  className={cn('inline-flex h-7 w-8 items-center justify-center rounded-[8px] transition-colors', view === id ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg')}
                >
                  {icon}
                </button>
              ))}
            </div>
          </div>
        )}

        {projects.isPending ? (
          <div className="mt-[76px] grid grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-4" role="status" aria-label="Loading projects">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[268px] rounded-[18px]" />
            ))}
          </div>
        ) : projects.isError ? (
          <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
        ) : all.length === 0 ? (
          <FirstRun onNew={() => setNewOpen(true)} onImport={() => setImportOpen(true)} />
        ) : list.length === 0 ? (
          <p className="py-20 text-center text-[14px] text-fg-muted">No projects match “{query}”.</p>
        ) : view === 'grid' ? (
          <ul className="grid grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-4">
            {list.map((p) => (
              <li key={p.id}>
                <ProjectCard project={p} starred={favorites.has(p.id)} onStar={() => favorites.toggle(p.id)} />
              </li>
            ))}
          </ul>
        ) : (
          <ProjectTable projects={list} isStarred={favorites.has} onStar={favorites.toggle} />
        )}
      </div>
      <NewProjectDialog open={newOpen} onOpenChange={setNewOpen} />
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </div>
  )
}

// ---- pieces -----------------------------------------------------------------------------------

const statusDot: Record<string, string> = {
  failed: 'bg-danger',
  crashed: 'bg-danger',
  queued: 'bg-warning',
  building: 'bg-warning',
  deploying: 'bg-warning',
}

type Preview = NonNullable<ProjectListItem['preview']>[number]

function ServiceTile({ s, size = 'md' }: { s: Preview; size?: 'md' | 'sm' }) {
  const dot = statusDot[s.status]
  return (
    <span
      title={`${s.name}${s.status ? ` · ${s.status === 'active' ? 'online' : s.status}` : ''}`}
      className={cn(
        'relative flex shrink-0 items-center justify-center bg-surface shadow-[0_0_0_0.5px_var(--border-strong),0_2px_6px_-2px_rgb(0_0_0/0.3)]',
        size === 'md' ? 'size-10 rounded-[11px]' : 'size-7 rounded-[8px]',
        !s.status && 'opacity-55',
      )}
    >
      <ServiceIcon service={{ kind: s.kind, template: s.template, icon: s.template }} source={{ type: s.sourceType } as SourceConfig} size="sm" className="bg-transparent" />
      {dot && (
        <span
          aria-hidden
          className={cn('absolute -top-0.5 -right-0.5 rounded-full ring-2 ring-surface-2', dot, size === 'md' ? 'size-2.5' : 'size-2', dot === 'bg-warning' && 'animate-pulse-dot')}
        />
      )}
    </span>
  )
}

/** "production · 4/4 online", or what is wrong there; other environments as "+1". */
function EnvLine({ envs }: { envs: EnvironmentSummary[] }) {
  if (envs.length === 0) return <span className="text-fg-subtle">No environments</span>
  const worst = [...envs].sort((a, b) => b.failing - a.failing || b.deploying - a.deploying)[0]
  const main = worst.failing || worst.deploying ? worst : envs[0]
  const tone = main.failing ? 'bg-danger' : main.deploying ? 'bg-warning animate-pulse-dot' : main.services && main.running === main.services ? 'bg-success' : 'bg-fg-subtle'
  const text = main.failing
    ? `${main.failing} failed`
    : main.deploying
      ? 'deploying'
      : main.services === 0
        ? 'no services'
        : `${main.running}/${main.services} online`
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className={cn('size-1.5 shrink-0 rounded-full', tone)} aria-hidden />
      <span className="truncate">
        <span className="text-fg">{main.name}</span>
        <span className={main.failing ? 'text-danger' : undefined}> · {text}</span>
      </span>
      {envs.length > 1 && (
        <span className="shrink-0 text-fg-subtle" title={envs.filter((e) => e !== main).map((e) => e.name).join(', ')}>
          +{envs.length - 1}
        </span>
      )}
    </span>
  )
}

function StarButton({ on, onClick, name }: { on: boolean; onClick: () => void; name: string }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={on ? `Remove ${name} from favorites` : `Add ${name} to favorites`}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onClick()
      }}
      className={cn(
        'inline-flex size-7 shrink-0 items-center justify-center rounded-[8px] transition-[opacity,color] hover:bg-surface-3',
        on ? 'text-warning' : 'text-fg-subtle opacity-0 group-hover:opacity-100 focus-visible:opacity-100 hover:text-fg',
      )}
    >
      <Star className={cn('size-4', on && 'fill-current')} />
    </button>
  )
}

function ProjectCard({ project: p, starred, onStar }: { project: ProjectListItem; starred: boolean; onStar: () => void }) {
  const services = p.preview ?? []
  const shown = services.slice(0, 8)
  return (
    <Link
      to="/projects/$projectId"
      params={{ projectId: p.id }}
      search={{}}
      className="group flex flex-col rounded-[18px] bg-surface-2/50 p-2 shadow-[inset_0_0_0_1px_var(--border)] transition-[background-color,box-shadow] duration-200 hover:bg-surface-2/80 hover:shadow-[inset_0_0_0_1px_var(--border-strong),0_18px_40px_-24px_rgb(0_0_0/0.5)]"
    >
      <div className="flex items-start gap-2 px-2.5 pt-2 pb-2.5">
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[15px] font-semibold">{p.name}</h2>
          {p.description && <p className="mt-0.5 truncate text-[12.5px] text-fg-muted">{p.description}</p>}
        </div>
        <StarButton on={starred} onClick={onStar} name={p.name} />
      </div>
      <div className="flex h-[150px] items-center justify-center rounded-[12px] bg-bg/60 bg-[radial-gradient(var(--border-strong)_1px,transparent_1px)] bg-[length:14px_14px] px-6">
        {services.length === 0 ? (
          <span className="text-[12.5px] text-fg-subtle">No services yet</span>
        ) : (
          <div className="flex max-w-[232px] flex-wrap items-center justify-center gap-2.5">
            {shown.map((s) => (
              <ServiceTile key={s.name} s={s} />
            ))}
            {services.length > shown.length && (
              <span className="flex size-10 items-center justify-center rounded-[11px] text-[12px] font-medium text-fg-muted">
                +{services.length - shown.length}
              </span>
            )}
          </div>
        )}
      </div>
      <div className="flex items-center gap-3 px-2.5 pt-2.5 pb-1.5 text-[12.5px] text-fg-muted">
        <EnvLine envs={p.environments ?? []} />
        <span className="ml-auto shrink-0 text-fg-subtle">{relativeTime(new Date(lastActivity(p)).toISOString())}</span>
      </div>
    </Link>
  )
}

function ProjectTable({ projects, isStarred, onStar }: { projects: ProjectListItem[]; isStarred: (id: string) => boolean; onStar: (id: string) => void }) {
  return (
    <div className="overflow-hidden rounded-[18px] bg-surface-2/50 shadow-[inset_0_0_0_1px_var(--border)]">
      <div className="grid grid-cols-[minmax(0,1.6fr)_minmax(0,1.3fr)_minmax(0,1.4fr)_7rem_2rem] gap-4 border-b border-border px-5 py-2.5 text-[12px] font-medium text-fg-subtle">
        <span>Project</span>
        <span>Services</span>
        <span>Status</span>
        <span className="text-right">Activity</span>
        <span />
      </div>
      <ul className="divide-y divide-border">
        {projects.map((p) => {
          const services = p.preview ?? []
          return (
            <li key={p.id}>
              <Link
                to="/projects/$projectId"
                params={{ projectId: p.id }}
                search={{}}
                className="group grid grid-cols-[minmax(0,1.6fr)_minmax(0,1.3fr)_minmax(0,1.4fr)_7rem_2rem] items-center gap-4 px-5 py-3 transition-colors hover:bg-surface-3/40"
              >
                <span className="min-w-0">
                  <span className="block truncate text-[14px] font-medium">{p.name}</span>
                  {p.description && <span className="block truncate text-[12px] text-fg-muted">{p.description}</span>}
                </span>
                <span className="flex min-w-0 items-center gap-1.5 overflow-hidden">
                  {services.slice(0, 6).map((s) => (
                    <ServiceTile key={s.name} s={s} size="sm" />
                  ))}
                  {services.length > 6 && <span className="text-[12px] text-fg-muted">+{services.length - 6}</span>}
                  {services.length === 0 && <span className="text-[12.5px] text-fg-subtle">None</span>}
                </span>
                <span className="min-w-0 text-[12.5px] text-fg-muted">
                  <EnvLine envs={p.environments ?? []} />
                </span>
                <span className="text-right text-[12.5px] text-fg-subtle">{relativeTime(new Date(lastActivity(p)).toISOString())}</span>
                <StarButton on={isStarred(p.id)} onClick={() => onStar(p.id)} name={p.name} />
              </Link>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** An empty installation shows the first step, with every way in (experience.md, "First run"). */
function FirstRun({ onNew, onImport }: { onNew: () => void; onImport: () => void }) {
  return (
    <div className="mx-auto mt-16 max-w-[620px] text-center animate-rise">
      <h2 className="text-[22px] font-semibold">Put your first app online</h2>
      <p className="mx-auto mt-2 max-w-md text-[15px] leading-relaxed text-fg-muted">
        A project holds an app and everything it needs: databases, buckets, domains and environments.
      </p>
      <div className="mt-8 grid grid-cols-2 gap-4 text-left">
        <FirstRunChoice icon={<Plus className="size-5" />} title="New Project" text="Deploy a GitHub repository, a container image or a database." onClick={onNew} />
        <FirstRunChoice icon={<Download className="size-5" />} title="Import from Railway" text="Bring a whole project over, with its variables, domains and data." onClick={onImport} />
      </div>
    </div>
  )
}

function FirstRunChoice({ icon, title, text, onClick }: { icon: ReactNode; title: string; text: string; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="rounded-[14px] bg-surface-2/60 p-5 shadow-[inset_0_0_0_1px_var(--border)] transition-colors hover:bg-surface-2">
      {icon}
      <h3 className="mt-3 text-[15px] font-semibold">{title}</h3>
      <p className="mt-1 text-[13px] text-fg-muted">{text}</p>
    </button>
  )
}
