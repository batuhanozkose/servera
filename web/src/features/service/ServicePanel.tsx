import { ExternalLink, Rocket, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import type { ServiceTab } from '@/app/router'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from '@/components/ui/Tabs'
import { isTypingTarget } from '@/lib/platform'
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
  const [pending, setPending] = useState(false)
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
    markPending: () => setPending(true),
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
        setPending(false)
        toast.success(`Deploying ${service.name}`)
        if (!isBucket) onTabChange('deployments')
      },
    })

  const domain = domains[0]

  return (
    <aside
      aria-label={`${service.name} inspector`}
      className="absolute inset-y-0 right-0 z-40 flex w-[clamp(540px,46vw,820px)] flex-col border-l border-border bg-surface shadow-[-24px_0_60px_-30px_rgb(0_0_0/0.35)] animate-slide-in"
    >
      <header className="flex items-start gap-3.5 px-6 pt-5 pb-4">
        <ServiceIcon service={service} source={config.source} size="lg" />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[20px] leading-tight font-semibold">{service.name}</h2>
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
          className="mx-6 mb-3 flex items-center justify-between gap-3 rounded-[10px] bg-surface-2 px-3.5 py-2 text-[13px]"
        >
          <span>Changes take effect on the next deploy.</span>
          <div className="flex gap-1.5">
            <Button size="xs" variant="ghost" onClick={() => setPending(false)}>
              Later
            </Button>
            <Button size="xs" variant="primary" loading={deploy.isPending} onClick={runDeploy}>
              Deploy Now
            </Button>
          </div>
        </div>
      )}

      <TabsRoot
        value={activeTab}
        onValueChange={(v) => onTabChange(v as ServiceTab)}
        className="flex min-h-0 flex-1 flex-col"
      >
        <TabsList label="Service sections" className="px-6">
          {tabs.map((t) => (
            <TabsTrigger key={t.id} value={t.id}>
              {t.label}
            </TabsTrigger>
          ))}
        </TabsList>
        <div className="min-h-0 flex-1 overflow-hidden border-t border-border">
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
