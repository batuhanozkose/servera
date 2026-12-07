import { Link } from '@tanstack/react-router'
import { FolderGit2, Plus } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { pluralize, relativeTime } from '@/lib/format'
import { useProjects } from '@/lib/queries'
import { ImportRailwayDialog } from './ImportRailwayDialog'
import { NewProjectDialog } from './NewProjectDialog'

export function ProjectsPage() {
  const projects = useProjects()
  const [newOpen, setNewOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-6xl px-8 py-10">
        <div className="mb-8 flex items-end justify-between gap-4">
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">Projects</h1>
            <p className="mt-1 text-[13px] text-fg-muted">Every project groups services, databases and environments.</p>
          </div>
          <div className="flex items-center gap-2">
            <Button onClick={() => setImportOpen(true)} icon={<RailwayGlyph />}>
              Import from Railway
            </Button>
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setNewOpen(true)}>
              New project
            </Button>
          </div>
        </div>

        {projects.isPending ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-4" role="status" aria-label="Loading projects">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[132px] rounded-xl" />
            ))}
          </div>
        ) : projects.isError ? (
          <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
        ) : projects.data.length === 0 ? (
          <EmptyState
            icon={<FolderGit2 className="size-5" />}
            title="No projects yet"
            description="Create a project, then deploy a GitHub repository, a Docker image or a database into it. Or import an existing Railway project."
            action={
              <div className="flex gap-2">
                <Button onClick={() => setImportOpen(true)}>Import from Railway</Button>
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setNewOpen(true)}>
                  New project
                </Button>
              </div>
            }
          />
        ) : (
          <ul className="grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-4">
            {projects.data.map((p) => (
              <li key={p.id}>
                <Link
                  to="/projects/$projectId"
                  params={{ projectId: p.id }}
                  search={{}}
                  className="group flex h-[132px] flex-col rounded-xl border border-border bg-surface p-4 shadow-card transition-colors hover:border-border-strong hover:bg-surface-2"
                >
                  <div className="flex items-start justify-between gap-2">
                    <h2 className="truncate text-[15px] font-medium">{p.name}</h2>
                  </div>
                  {p.description ? (
                    <p className="mt-1 line-clamp-2 text-[13px] text-fg-muted">{p.description}</p>
                  ) : (
                    <p className="mt-1 text-[13px] text-fg-subtle">No description</p>
                  )}
                  <div className="mt-auto flex items-center justify-between text-xs text-fg-muted">
                    <span>{pluralize(p.services, 'service')}</span>
                    <span title={new Date(p.updatedAt).toLocaleString()}>Updated {relativeTime(p.updatedAt)}</span>
                  </div>
                </Link>
              </li>
            ))}
            <li>
              <button
                type="button"
                onClick={() => setNewOpen(true)}
                className="flex h-[132px] w-full flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-border text-[13px] text-fg-muted transition-colors hover:border-border-strong hover:text-fg"
              >
                <Plus className="size-4" />
                New project
              </button>
            </li>
          </ul>
        )}
      </div>
      <NewProjectDialog open={newOpen} onOpenChange={setNewOpen} />
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </div>
  )
}

function RailwayGlyph() {
  return (
    <svg viewBox="0 0 24 24" className="size-3.5" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden>
      <path d="M4 7h16M4 12h16M4 17h16" strokeLinecap="round" />
    </svg>
  )
}
