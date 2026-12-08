import * as RT from '@radix-ui/react-tabs'
import { Activity, Archive, ExternalLink, FileText, Gauge, Rocket, Settings2, SlidersHorizontal, X } from 'lucide-react'
import type { ReactNode } from 'react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import type { ServiceTab } from '@/app/router'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { TabsContent, TabsRoot } from '@/components/ui/Tabs'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'
import { pendingChanges } from '@/lib/pending'
import { useDeploy } from '@/lib/queries'
import { serviceKindLabel } from '@/lib/serviceKind'
import type { CanvasService, Environment } from '@/lib/types'
import { BackupsTab } from './BackupsTab'
import { BucketTab } from './BucketTab'
import { DeploymentsTab } from './DeploymentsTab'
import { LogsTab } from './LogsTab'
import { useMetricsHistory, type MetricsHistory } from './metricsHistory'
import { OverviewTab } from './OverviewTab'
import { SettingsTab } from './SettingsTab'
import { VariablesTab } from './VariablesTab'

export interface ServicePanelContext {
  projectId: string
  environment: Environment
  node: CanvasService
  allServices: CanvasService[]
  /** Call after a change that only takes effect on the next deploy. */
  markPending: () => void
  /** Per-replica CPU/memory samples collected while the panel is open. */
  history: MetricsHistory
  /** Opens another service's panel (e.g. a database restored to a point in time). */
  selectService: (id: string) => void
}

/** The sections a service shows, in order: the first one always answers "is it OK?". */
const sectionIcons: Partial<Record<ServiceTab, ReactNode>> = {
  overview: <Gauge />,
  deployments: <Rocket />,
  logs: <FileText />,
  variables: <SlidersHorizontal />,
  settings: <Settings2 />,
  backups: <Archive />,
  metrics: <Activity />,
}

function sectionsFor(kind: string): Array<{ id: ServiceTab; label: string }> {
  if (kind === 'bucket') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  if (kind === 'database') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'backups', label: 'Backups' },
      { id: 'logs', label: 'Logs' },
      { id: 'variables', label: 'Variables' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  return [
    { id: 'overview', label: 'Overview' },
    { id: 'deployments', label: 'Deployments' },
    { id: 'logs', label: 'Logs' },
    { id: 'variables', label: 'Variables' },
    { id: 'settings', label: 'Settings' },
  ]
}

/** Old links and the palette still name these sections; they live elsewhere now. */
const aliases: Partial<Record<ServiceTab, ServiceTab>> = { metrics: 'overview', bucket: 'overview' }

/**
 * The inspector (experience.md): the selected service, beside the canvas so the context stays in
 * view. A segmented control switches its sections; 1–5 on the keyboard too.
 */
export function ServicePanel({
  projectId,
  environment,
  node,
  allServices,
  tab,
  onTabChange,
  deploymentId,
  onDeploymentChange,
  onClose,
  onSelectService,
}: {
  projectId: string
  environment: Environment
  node: CanvasService
  allServices: CanvasService[]
  tab: ServiceTab
  onTabChange: (tab: ServiceTab) => void
  deploymentId: string | undefined
  onDeploymentChange: (id: string | undefined) => void
  onClose: () => void
  onSelectService: (id: string) => void
}) {
  const { service, config, domains } = node
  const isBucket = service.kind === 'bucket'
  const [edited, setEdited] = useState(false)
  const changes = pendingChanges(node)
  const pending = edited || changes.any
  const deploy = useDeploy(projectId, environment.id)
  const tabs = sectionsFor(service.kind)
  const wanted = aliases[tab] ?? tab
  const activeTab = tabs.some((t) => t.id === wanted) ? wanted : tabs[0].id
  const history = useMetricsHistory(node)
  const ctx: ServicePanelContext = {
    projectId,
    environment,
    node,
    allServices,
    markPending: () => setEdited(true),
    history,
    selectService: onSelectService,
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target)) return
      if (document.querySelector('[role="dialog"]')) return
      const n = Number(e.key)
      if (n >= 1 && n <= tabs.length) {
        e.preventDefault()
        onTabChange(tabs[n - 1].id)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const canDeploy = Boolean(config.source.type) || isBucket
  const runDeploy = () =>
    deploy.mutate(service.id, {
      onSuccess: () => {
        setEdited(false)
        toast.success(`Deploying ${service.name}`)
        if (!isBucket) onTabChange('deployments')
      },
    })

  const domain = domains[0]

  return (
    <aside
      aria-label={`${service.name} inspector`}
      data-inspector
      className="absolute top-3 right-3 bottom-3 z-40 flex w-[clamp(540px,44vw,800px)] flex-col overflow-hidden rounded-[22px] bg-surface shadow-[0_30px_80px_-20px_rgb(0_0_0/0.45),0_0_0_0.5px_var(--border-strong)] animate-slide-in"
    >
      <header className="flex items-start gap-4 px-7 pt-6 pb-5">
        <ServiceIcon service={service} source={config.source} size="lg" />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[24px] leading-tight font-bold">{service.name}</h2>
          <div className="mt-1 flex min-w-0 items-center gap-1.5 text-[13px] text-fg-muted">
            <span className="shrink-0">{serviceKindLabel(service, config.source)}</span>
            {domain && (
              <>
                <span aria-hidden>·</span>
                <a
                  href={`${domain.hostname.endsWith('.localhost') ? 'http' : 'https'}://${domain.hostname}`}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex min-w-0 items-center gap-1 text-fg hover:underline"
                >
                  <span className="truncate">{domain.hostname}</span>
                  <ExternalLink className="size-3 shrink-0 text-fg-muted" />
                </a>
              </>
            )}
          </div>
        </div>
        {canDeploy && (
          <Button
            variant="primary"
            size="sm"
            icon={<Rocket className="size-3.5" />}
            loading={deploy.isPending}
            onClick={runDeploy}
            title={isBucket ? 'Create the bucket in this environment if it is missing' : 'Build and deploy the latest source'}
          >
            Deploy
          </Button>
        )}
        <button
          type="button"
          aria-label="Close (Esc)"
          onClick={onClose}
          className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-surface-2 text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
        >
          <X className="size-3.5" />
        </button>
      </header>

      {pending && (
        <div
          role="status"
          className="mx-6 mb-4 flex items-center justify-between gap-3 rounded-[14px] bg-change-soft py-2 pr-2 pl-4 text-[13px]"
        >
          <span className="flex min-w-0 items-center gap-2.5">
            <span className="size-2 shrink-0 rounded-full bg-change" aria-hidden />
            <span className="min-w-0">
              <span className="font-semibold text-change">{changes.label || 'Changes saved'}</span>
              <span className="text-fg-muted"> · they take effect on the next deploy.</span>
            </span>
          </span>
          <button
            type="button"
            onClick={runDeploy}
            disabled={deploy.isPending}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[10px] bg-change px-3.5 text-[13px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-60"
          >
            <Rocket className="size-3.5" />
            Deploy Now
          </button>
        </div>
      )}

      <TabsRoot
        value={activeTab}
        onValueChange={(v) => onTabChange(v as ServiceTab)}
        className="flex min-h-0 flex-1 flex-col"
      >
        {/* A toolbar of sections, icon over label, as in a macOS settings window. */}
        <RT.List aria-label="Service sections" className="flex items-stretch gap-1 border-b border-border px-5 pb-2">
          {tabs.map((t) => (
            <RT.Trigger
              key={t.id}
              value={t.id}
              className={cn(
                'group flex min-w-[76px] flex-col items-center gap-1 rounded-[10px] px-3 pt-2 pb-1.5 text-[11.5px] font-medium text-fg-muted transition-colors',
                'hover:bg-surface-2 hover:text-fg data-[state=active]:bg-surface-2 data-[state=active]:text-fg',
                '[&_svg]:size-[18px] [&_svg]:stroke-[1.75]',
              )}
            >
              <span className="relative">
                {sectionIcons[t.id]}
                {((t.id === 'variables' && changes.variables) || (t.id === 'settings' && changes.settings)) && (
                  <span
                    aria-label="changed"
                    className="absolute -top-0.5 -right-1 size-2 rounded-full bg-change ring-2 ring-surface"
                  />
                )}
              </span>
              {t.label}
            </RT.Trigger>
          ))}
        </RT.List>
        <div className="min-h-0 flex-1 overflow-hidden">
          <TabsContent value="overview" className="h-full overflow-y-auto focus:outline-none">
            {isBucket ? <BucketTab ctx={ctx} /> : <OverviewTab ctx={ctx} onShowLogs={() => onTabChange('logs')} />}
          </TabsContent>
          {!isBucket && (
            <>
              <TabsContent value="deployments" className="h-full overflow-y-auto focus:outline-none">
                <DeploymentsTab ctx={ctx} deploymentId={deploymentId} onDeploymentChange={onDeploymentChange} />
              </TabsContent>
              <TabsContent value="logs" className="h-full focus:outline-none">
                <LogsTab ctx={ctx} />
              </TabsContent>
              <TabsContent value="variables" className="h-full overflow-y-auto focus:outline-none">
                <VariablesTab ctx={ctx} />
              </TabsContent>
            </>
          )}
          <TabsContent value="settings" className="h-full overflow-y-auto focus:outline-none">
            <SettingsTab ctx={ctx} onDeleted={onClose} />
          </TabsContent>
          {service.kind === 'database' && (
            <TabsContent value="backups" className="h-full overflow-y-auto focus:outline-none">
              <BackupsTab ctx={ctx} />
            </TabsContent>
          )}
        </div>
      </TabsRoot>
    </aside>
  )
}
