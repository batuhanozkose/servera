import { ExternalLink, Rocket, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import type { ServiceTab } from '@/app/router'
import { ServiceIcon } from '@/components/ServiceIcon'
import { serviceKindLabel } from '@/lib/serviceKind'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from '@/components/ui/Tabs'
import { isTypingTarget } from '@/lib/platform'
import { useDeploy } from '@/lib/queries'
import { serviceStatusInfo } from '@/lib/status'
import type { CanvasService, Environment } from '@/lib/types'
import { BackupsTab } from './BackupsTab'
import { BucketTab } from './BucketTab'
import { DeploymentsTab } from './DeploymentsTab'
import { LogsTab } from './LogsTab'
import { useMetricsHistory, type MetricsHistory } from './metricsHistory'
import { MetricsTab } from './MetricsTab'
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
  const { service, config, deployment, domains } = node
  const isDatabase = service.kind === 'database'
  const isBucket = service.kind === 'bucket'
  const [pending, setPending] = useState(false)
  const deploy = useDeploy(projectId, environment.id)
  const status = serviceStatusInfo(deployment)
  // A bucket runs nothing: no logs, metrics or variables of its own.
  const tabs: Array<{ id: ServiceTab; label: string }> = isBucket
    ? [
        { id: 'bucket', label: 'Bucket' },
        { id: 'deployments', label: 'Deployments' },
        { id: 'settings', label: 'Settings' },
      ]
    : [
        { id: 'deployments', label: 'Deployments' },
        { id: 'logs', label: 'Logs' },
        { id: 'variables', label: 'Variables' },
        { id: 'metrics', label: 'Metrics' },
        { id: 'settings', label: 'Settings' },
        ...(isDatabase ? [{ id: 'backups' as const, label: 'Backups' }] : []),
      ]
  const activeTab = tabs.some((t) => t.id === tab) ? tab : tabs[0].id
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

  const runDeploy = () =>
    deploy.mutate(service.id, {
      onSuccess: () => {
        setPending(false)
        toast.success(`Deploying ${service.name}`)
        onTabChange('deployments')
      },
    })

  const domain = domains[0]

  return (
    <aside
      aria-label={`${service.name} service`}
      className="absolute inset-y-0 right-0 z-40 flex w-[clamp(560px,48vw,860px)] flex-col border-l border-border bg-surface shadow-pop animate-slide-in"
    >
      <header className="flex items-start gap-3 px-5 pt-4 pb-3">
        <ServiceIcon service={service} source={config.source} size="lg" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h2 className="truncate text-[16px] font-semibold tracking-tight">{service.name}</h2>
            <StatusBadge info={status} />
          </div>
          <div className="mt-0.5 flex min-w-0 items-center gap-2 text-xs text-fg-muted">
            <span className="shrink-0">{serviceKindLabel(service, config.source)}</span>
            {domain && (
              <>
                <span aria-hidden>·</span>
                <a
                  href={`${domain.hostname.endsWith('.localhost') ? 'http' : 'https'}://${domain.hostname}`}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex min-w-0 items-center gap-1 text-accent-text hover:underline"
                >
                  <span className="truncate">{domain.hostname}</span>
                  <ExternalLink className="size-3 shrink-0" />
                </a>
              </>
            )}
          </div>
        </div>
        <Button
          variant="primary"
          size="sm"
          icon={<Rocket className="size-3.5" />}
          loading={deploy.isPending}
          onClick={runDeploy}
          disabled={!config.source.type && !isBucket}
          title={!config.source.type && !isBucket ? 'Connect a repository or an image in Settings first' : undefined}
        >
          Deploy
        </Button>
        <IconButton label="Close panel (Esc)" onClick={onClose}>
          <X className="size-4" />
        </IconButton>
      </header>

      {pending && (
        <div
          role="status"
          className="mx-5 mb-3 flex items-center justify-between gap-3 rounded-lg border border-accent/40 bg-accent-soft px-3 py-2 text-[13px]"
        >
          <span>Changes apply on the next deploy.</span>
          <div className="flex gap-1.5">
            <Button size="xs" variant="ghost" onClick={() => setPending(false)}>
              Later
            </Button>
            <Button size="xs" variant="primary" loading={deploy.isPending} onClick={runDeploy}>
              Deploy now
            </Button>
          </div>
        </div>
      )}

      <TabsRoot
        value={activeTab}
        onValueChange={(v) => onTabChange(v as ServiceTab)}
        className="flex min-h-0 flex-1 flex-col"
      >
        <TabsList label="Service sections" className="px-4">
          {tabs.map((t) => (
            <TabsTrigger key={t.id} value={t.id}>
              {t.label}
            </TabsTrigger>
          ))}
        </TabsList>
        <div className="min-h-0 flex-1 overflow-hidden">
          <TabsContent value="deployments" className="h-full overflow-y-auto focus:outline-none">
            <DeploymentsTab ctx={ctx} deploymentId={deploymentId} onDeploymentChange={onDeploymentChange} />
          </TabsContent>
          <TabsContent value="logs" className="h-full focus:outline-none">
            <LogsTab ctx={ctx} />
          </TabsContent>
          <TabsContent value="variables" className="h-full overflow-y-auto focus:outline-none">
            <VariablesTab ctx={ctx} />
          </TabsContent>
          <TabsContent value="metrics" className="h-full overflow-y-auto focus:outline-none">
            <MetricsTab ctx={ctx} />
          </TabsContent>
          <TabsContent value="settings" className="h-full overflow-y-auto focus:outline-none">
            <SettingsTab ctx={ctx} onDeleted={onClose} />
          </TabsContent>
          {isBucket && (
            <TabsContent value="bucket" className="h-full overflow-y-auto focus:outline-none">
              <BucketTab ctx={ctx} />
            </TabsContent>
          )}
          {isDatabase && (
            <TabsContent value="backups" className="h-full overflow-y-auto focus:outline-none">
              <BackupsTab ctx={ctx} />
            </TabsContent>
          )}
        </div>
      </TabsRoot>
    </aside>
  )
}
