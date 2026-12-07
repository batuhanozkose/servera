import { ExternalLink, FileText, RotateCcw } from 'lucide-react'
import type { ReactNode } from 'react'
import { toast } from 'sonner'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { relativeTime, shortSha } from '@/lib/format'
import { useRedeploy } from '@/lib/queries'
import { serviceStatusInfo } from '@/lib/status'
import { MetricsTab } from './MetricsTab'
import type { ServicePanelContext } from './ServicePanel'

/**
 * The first thing a service shows: is it OK? (experience.md, "Inspector"). When it is not, the
 * failure and the action that fixes it come first; otherwise the facts and live activity.
 */
export function OverviewTab({ ctx, onShowLogs }: { ctx: ServicePanelContext; onShowLogs: () => void }) {
  const { service, deployment, domains, config, replicas } = ctx.node
  const status = serviceStatusInfo(deployment)
  const redeploy = useRedeploy(ctx.projectId, ctx.environment.id)
  const failed = deployment && (deployment.status === 'failed' || deployment.status === 'crashed')
  const domain = domains[0]
  const source = deployment?.source
  const restarts = replicas?.reduce((n, r) => n + r.restarts, 0) ?? 0

  const since =
    deployment?.status === 'active'
      ? `since ${relativeTime(deployment.startedAt ?? deployment.createdAt)}`
      : deployment
        ? relativeTime(deployment.updatedAt)
        : ''

  return (
    <div className="flex flex-col gap-6 p-5 pb-24">
      <section
        className={
          failed
            ? 'rounded-[14px] bg-danger-soft p-4'
            : 'rounded-[14px] bg-surface-2/70 p-4'
        }
      >
        <div className="flex items-center gap-2">
          <StatusDot info={status} className="size-2.5 [&>span]:size-2.5" />
          <h3 className={failed ? 'text-[20px] font-semibold text-danger' : 'text-[20px] font-semibold'}>{status.label}</h3>
          {since && <span className="text-[13px] text-fg-muted">{since}</span>}
        </div>
        {failed ? (
          <>
            <p className="mt-2 text-[13px] leading-relaxed text-fg">
              {deployment.statusDetail || 'The deployment stopped without a message.'}
            </p>
            <div className="mt-4 flex gap-2">
              <Button
                variant="primary"
                size="sm"
                icon={<RotateCcw className="size-3.5" />}
                loading={redeploy.isPending}
                onClick={() =>
                  redeploy.mutate(
                    { id: deployment.id, serviceId: service.id },
                    { onSuccess: () => toast.success(`Redeploying ${service.name}`) },
                  )
                }
              >
                Redeploy
              </Button>
              <Button size="sm" icon={<FileText className="size-3.5" />} onClick={onShowLogs}>
                View Logs
              </Button>
            </div>
          </>
        ) : !deployment ? (
          <p className="mt-2 text-[13px] text-fg-muted">
            {config.source.type
              ? 'It has not been deployed yet. Deploy it to put it online.'
              : 'Connect a repository or an image in Settings, or upload code with servera up.'}
          </p>
        ) : restarts > 0 ? (
          <p className="mt-2 text-[13px] text-fg-muted">
            Restarted {restarts === 1 ? 'once' : `${restarts} times`} since it started.
          </p>
        ) : null}
      </section>

      <section>
        <h3 className="mb-2 px-1 text-[13px] font-semibold">Details</h3>
        <dl className="divide-y divide-border overflow-hidden rounded-[12px] bg-surface-2/70 text-[13px]">
          {domain && (
            <Row label="Address">
              <a
                href={`${domain.hostname.endsWith('.localhost') ? 'http' : 'https'}://${domain.hostname}`}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex min-w-0 items-center gap-1 font-medium hover:underline"
              >
                <span className="truncate">{domain.hostname}</span>
                <ExternalLink className="size-3 shrink-0 text-fg-muted" />
              </a>
              {domains.length > 1 && <span className="ml-1.5 text-fg-subtle">+{domains.length - 1} more</span>}
            </Row>
          )}
          {source?.repo || config.source.repo ? (
            <Row label="Source">
              <span className="truncate">
                {config.source.repo?.replace(/^https:\/\/github\.com\//, '').replace(/\.git$/, '')}
                {config.source.branch ? ` · ${config.source.branch}` : ''}
              </span>
            </Row>
          ) : config.source.image ? (
            <Row label="Image">
              <span className="truncate font-mono text-[12px]">{config.source.image}</span>
            </Row>
          ) : null}
          {source?.commit && (
            <Row label="Commit">
              <span className="min-w-0 truncate">
                <span className="font-mono text-[12px]">{shortSha(source.commit)}</span>
                {source.message && <span className="text-fg-muted"> · {source.message}</span>}
              </span>
            </Row>
          )}
          {deployment && (
            <Row label="Deployed">
              <span title={new Date(deployment.createdAt).toLocaleString()}>
                {relativeTime(deployment.createdAt)}
                <span className="text-fg-muted"> · {triggerName(deployment.trigger)}</span>
              </span>
            </Row>
          )}
          {replicas && replicas.length > 0 && (
            <Row label="Instances">
              {replicas.length} running{config.deploy.replicas && config.deploy.replicas > 1 ? ` of ${config.deploy.replicas}` : ''}
            </Row>
          )}
          <Row label="Private address">
            <span className="truncate font-mono text-[12px]">{service.slug}.servera.internal</span>
            <CopyButton value={`${service.slug}.servera.internal`} />
          </Row>
        </dl>
      </section>

      {deployment?.status === 'active' && (
        <section className="-mx-5 -mb-24">
          <h3 className="mb-0 px-6 text-[13px] font-semibold">Activity</h3>
          <MetricsTab ctx={ctx} />
        </section>
      )}
    </div>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-[40px] items-center gap-4 px-3.5 py-2">
      <dt className="w-32 shrink-0 text-fg-muted">{label}</dt>
      <dd className="flex min-w-0 flex-1 items-center justify-end gap-1 text-right">{children}</dd>
    </div>
  )
}

function triggerName(trigger: string): string {
  const names: Record<string, string> = {
    manual: 'deployed by hand',
    push: 'from a push',
    create: 'when created',
    import: 'imported',
    redeploy: 'redeployed',
    rollback: 'rolled back',
    config: 'after a settings change',
    move: 'moved to another server',
    schedule: 'on schedule',
    'data-import': 'after its data was imported',
    'password-rotation': 'after a password change',
    'bucket-credentials': 'after new bucket credentials',
    'bucket-recreated': 'after its bucket was recreated',
  }
  return names[trigger] ?? trigger
}
