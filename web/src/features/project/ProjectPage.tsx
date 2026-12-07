import { useNavigate } from '@tanstack/react-router'
import { Ellipsis, Plus, Settings } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { HeaderSlot } from '@/app/headerSlot'
import { projectRoute, type ServiceTab } from '@/app/router'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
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
        {project.data ? (
          <h1 className="truncate text-[15px] font-semibold" title={project.data.project.name}>
            {project.data.project.name}
          </h1>
        ) : (
          <Skeleton className="h-4 w-28" />
        )}
        {env && (
          <div className="ml-2">
            <EnvironmentSwitcher
              projectId={projectId}
              environments={environments}
              current={env}
              onSelect={(id) => setSearch({ env: id, deployment: undefined })}
            />
          </div>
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
          title={`Add an app, database or bucket (${modKey}K)`}
        >
          Add
        </Button>
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton label="More" tooltip={false} disabled={!project.data}>
              <Ellipsis className="size-4" />
            </IconButton>
          </MenuTrigger>
          <MenuContent>
            <MenuItem icon={<Settings />} onSelect={() => setSettingsOpen(true)}>
              Project Settings…
            </MenuItem>
          </MenuContent>
        </MenuRoot>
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
          tab={search.tab ?? 'overview'}
          onTabChange={(tab) => setSearch({ tab, deployment: undefined })}
          deploymentId={search.deployment}
          onDeploymentChange={(id) => setSearch({ deployment: id })}
          onClose={() => selectService(undefined)}
          onSelectService={(id) => selectService(id, 'overview')}
        />
      )}

      {env && (
        <CommandPalette
          open={paletteOpen}
          onOpenChange={setPaletteOpen}
          projectId={projectId}
          environmentId={env.id}
          services={services}
          onCreated={(id, kind) => selectService(id, kind === 'bucket' ? 'overview' : 'deployments')}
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
