import { useNavigate } from '@tanstack/react-router'
import { ChevronRight, Plus, Settings } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { HeaderSlot } from '@/app/headerSlot'
import { projectRoute, type ServiceTab } from '@/app/router'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Kbd } from '@/components/ui/Kbd'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { isTypingTarget, modKey } from '@/lib/platform'
import { useCanvas, useProject } from '@/lib/queries'
import { ServicePanel } from '../service/ServicePanel'
import { CommandPalette } from './CommandPalette'
import { EnvironmentSwitcher } from './EnvironmentSwitcher'
import { ProjectCanvas } from './ProjectCanvas'
import { ProjectSettingsDialog } from './ProjectSettingsDialog'

export function ProjectPage() {
  const { projectId } = projectRoute.useParams()
  const search = projectRoute.useSearch()
  const navigate = useNavigate({ from: projectRoute.fullPath })
  const project = useProject(projectId)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)

  const environments = useMemo(() => project.data?.environments ?? [], [project.data])
  const env =
    environments.find((e) => e.id === search.env) ??
    environments.find((e) => e.slug === 'production') ??
    environments[0]
  const canvas = useCanvas(projectId, env?.id)
  const services = useMemo(() => canvas.data?.services ?? [], [canvas.data])
  const selected = services.find((s) => s.service.id === search.service)

  const setSearch = useCallback(
    (patch: Partial<typeof search>) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true }),
    [navigate],
  )
  const selectService = useCallback(
    (id: string | undefined, tab?: ServiceTab) =>
      setSearch({ service: id, tab: id ? tab : undefined, deployment: undefined }),
    [setSearch],
  )

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen((o) => !o)
        return
      }
      if (e.key === 'Escape' && search.service && !isTypingTarget(e.target) && !document.querySelector('[role="dialog"]')) {
        selectService(undefined)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [search.service, selectService])

  if (project.isError) {
    return (
      <div className="p-8">
        <ErrorState message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
      </div>
    )
  }

  return (
    <div className="absolute inset-0 flex">
      <HeaderSlot side="left">
        <ChevronRight className="size-4 shrink-0 text-fg-subtle" aria-hidden />
        {project.data ? (
          <span className="truncate px-1 text-[13px] font-medium" title={project.data.project.name}>
            {project.data.project.name}
          </span>
        ) : (
          <Skeleton className="h-4 w-28" />
        )}
        {env && (
          <>
            <ChevronRight className="size-4 shrink-0 text-fg-subtle" aria-hidden />
            <EnvironmentSwitcher
              projectId={projectId}
              environments={environments}
              current={env}
              onSelect={(id) => setSearch({ env: id, deployment: undefined })}
            />
          </>
        )}
      </HeaderSlot>
      <HeaderSlot side="right">
        <Button
          size="sm"
          variant="primary"
          icon={<Plus className="size-3.5" />}
          onClick={() => setPaletteOpen(true)}
          disabled={!env}
          aria-keyshortcuts="Meta+K Control+K"
        >
          Create
          <Kbd className="ml-1 h-4 border-white/25 bg-white/10 text-[10px] text-accent-fg">{modKey}K</Kbd>
        </Button>
        <IconButton label="Project settings" onClick={() => setSettingsOpen(true)} disabled={!project.data}>
          <Settings className="size-4" />
        </IconButton>
      </HeaderSlot>

      <div className="relative min-w-0 flex-1">
        {canvas.isError ? (
          <div className="p-8">
            <ErrorState message={errorMessage(canvas.error)} onRetry={() => void canvas.refetch()} />
          </div>
        ) : !canvas.data || !env ? (
          <CanvasSkeleton />
        ) : (
          <ProjectCanvas
            projectId={projectId}
            environmentId={env.id}
            services={services}
            selectedId={search.service}
            onSelect={(id) => selectService(id, search.tab)}
            onCreate={() => setPaletteOpen(true)}
          />
        )}
      </div>

      {selected && env && (
        <ServicePanel
          key={`${selected.service.id}:${env.id}`}
          projectId={projectId}
          environment={env}
          node={selected}
          allServices={services}
          tab={search.tab ?? 'deployments'}
          onTabChange={(tab) => setSearch({ tab, deployment: undefined })}
          deploymentId={search.deployment}
          onDeploymentChange={(id) => setSearch({ deployment: id })}
          onClose={() => selectService(undefined)}
          onSelectService={(id) => selectService(id, 'deployments')}
        />
      )}

      {env && (
        <CommandPalette
          open={paletteOpen}
          onOpenChange={setPaletteOpen}
          projectId={projectId}
          environmentId={env.id}
          services={services}
          onCreated={(id, kind) => selectService(id, kind === 'bucket' ? 'bucket' : 'deployments')}
          onSelectService={(id) => selectService(id)}
        />
      )}
      {project.data && env && (
        <ProjectSettingsDialog
          open={settingsOpen}
          onOpenChange={setSettingsOpen}
          project={project.data.project}
          environments={environments}
          environment={env}
        />
      )}
    </div>
  )
}

function CanvasSkeleton() {
  return (
    <div className="flex h-full items-center justify-center gap-6" role="status" aria-label="Loading canvas">
      <Skeleton className="h-[116px] w-[260px] rounded-xl" />
      <Skeleton className="h-[116px] w-[260px] rounded-xl" />
    </div>
  )
}
