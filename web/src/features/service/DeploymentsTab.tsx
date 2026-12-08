import { ArrowLeft, Ban, Container, Ellipsis, GitCommitHorizontal, RotateCcw, Rocket, ScrollText, Square, Undo2 } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { StatusBadge, StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, duration, relativeTime, shortSha } from '@/lib/format'
import { useDeploymentLogs } from '@/lib/logStreams'
import { useCancelDeployment, useDeploy, useDeployments, useRedeploy } from '@/lib/queries'
import { deploymentStatusInfo, isInProgress } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { LogViewer } from './LogViewer'
import { triggerName } from '@/lib/triggers'
import type { ServicePanelContext } from './ServicePanel'

const toneText: Record<string, string> = {
  success: 'text-success',
  warning: 'text-warning',
  danger: 'text-danger',
  neutral: 'text-fg-muted',
  info: 'text-fg-muted',
}

export function DeploymentsTab({
  ctx,
  deploymentId,
  onDeploymentChange,
}: {
  ctx: ServicePanelContext
  deploymentId: string | undefined
  onDeploymentChange: (id: string | undefined) => void
}) {
  const { service } = ctx.node
  const list = useDeployments(service.id, ctx.environment.id)
  const actions = useDeploymentActions(ctx)

  if (deploymentId) {
    const fromList = list.data?.find((d) => d.id === deploymentId) ?? null
    return (
      <DeploymentDetail
        deploymentId={deploymentId}
        initial={fromList}
        isLatestActive={fromList?.id === list.data?.find((d) => d.status === 'active')?.id}
        actions={actions}
        onBack={() => onDeploymentChange(undefined)}
      />
    )
  }

  return (
    <div className="flex flex-col gap-8 px-7 pt-6 pb-10">
      {list.isPending ? (
        <SkeletonRows rows={5} />
      ) : list.isError ? (
        <ErrorState message={errorMessage(list.error)} onRetry={() => void list.refetch()} />
      ) : list.data.length === 0 ? (
        <EmptyState
          icon={<Rocket className="size-5" />}
          title="No deployments yet"
          description={
            ctx.node.config.source.type
              ? 'Deploy the service to build and start it.'
              : 'Connect a repository or an image in Settings, then deploy.'
          }
          action={
            ctx.node.config.source.type ? (
              <Button variant="primary" loading={actions.deploy.isPending} onClick={() => actions.deploy.mutate(service.id)}>
                Deploy Now
              </Button>
            ) : undefined
          }
        />
      ) : (
        <DeploymentList list={list.data} actions={actions} onOpen={onDeploymentChange} />
      )}
    </div>
  )
}

/** The live deployment leads; the rest is history, newest first, as one grouped list. */
function DeploymentList({
  list,
  actions,
  onOpen,
}: {
  list: Deployment[]
  actions: Actions
  onOpen: (id: string) => void
}) {
  const current = list.find((d) => d.status === 'active')
  const inFlight = list.filter((d) => isInProgress(d.status))
  const history = list.filter((d) => d !== current && !inFlight.includes(d))
  return (
    <>
      {inFlight.length > 0 && (
        <Group title="In Progress">
          {inFlight.map((d) => (
            <DeploymentRow key={d.id} deployment={d} isCurrent={false} actions={actions} onOpen={() => onOpen(d.id)} />
          ))}
        </Group>
      )}
      {current && (
        <Group title="Live Now">
          <DeploymentRow deployment={current} isCurrent actions={actions} onOpen={() => onOpen(current.id)} />
        </Group>
      )}
      {history.length > 0 && (
        <Group title="History">
          {history.map((d) => (
            <DeploymentRow key={d.id} deployment={d} isCurrent={false} actions={actions} onOpen={() => onOpen(d.id)} />
          ))}
        </Group>
      )}
    </>
  )
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2.5 px-1 text-[13px] font-semibold text-fg-muted">{title}</h3>
      <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">{children}</ul>
    </section>
  )
}

type Actions = ReturnType<typeof useDeploymentActions>

function useDeploymentActions(ctx: ServicePanelContext) {
  const deploy = useDeploy(ctx.projectId, ctx.environment.id)
  const redeploy = useRedeploy(ctx.projectId, ctx.environment.id)
  const cancel = useCancelDeployment(ctx.projectId, ctx.environment.id)
  const serviceId = ctx.node.service.id
  return {
    deploy,
    redeploy: (d: Deployment, rollback: boolean) =>
      redeploy.mutate(
        { id: d.id, rollback, serviceId },
        { onSuccess: () => toast.success(rollback ? 'Rolling back' : 'Redeploying') },
      ),
    cancel: (d: Deployment, onDone?: () => void) =>
      cancel.mutate(
        { id: d.id, serviceId },
        {
          onSuccess: () => {
            toast.success(isInProgress(d.status) ? 'Deployment cancelled' : 'Deployment stopped')
            onDone?.()
          },
        },
      ),
    cancelPending: cancel.isPending,
    redeployPending: redeploy.isPending,
  }
}

function sourceSummary(d: Deployment) {
  if (d.source.commit) {
    return {
      icon: <GitCommitHorizontal className="size-3.5 shrink-0" />,
      sha: shortSha(d.source.commit),
      text: d.source.message?.split('\n')[0] || d.source.branch || d.source.repo || '',
    }
  }
  const image = d.source.image || d.image || d.config.source.image
  if (image) return { icon: <Container className="size-3.5 shrink-0" />, sha: '', text: image }
  return { icon: <GitCommitHorizontal className="size-3.5 shrink-0" />, sha: '', text: d.config.source.repo ?? '' }
}

function deploymentDuration(d: Deployment): string {
  const start = new Date(d.createdAt).getTime()
  const end = d.finishedAt
    ? new Date(d.finishedAt).getTime()
    : d.status === 'active'
      ? new Date(d.updatedAt).getTime()
      : Date.now()
  return duration(end - start)
}

function DeploymentRow({
  deployment: d,
  isCurrent,
  actions,
  onOpen,
}: {
  deployment: Deployment
  isCurrent: boolean
  actions: Actions
  onOpen: () => void
}) {
  const info = deploymentStatusInfo(d.status)
  const src = sourceSummary(d)
  const [confirmStop, setConfirmStop] = useState(false)
  const openingDialog = useRef(false)
  return (
    <li
      className={cn(
        'group flex items-center gap-3 px-5 transition-colors hover:bg-surface-3/40',
        isCurrent ? 'min-h-[84px]' : 'min-h-[68px]',
      )}
    >
      <button
        type="button"
        onClick={onOpen}
        className="flex min-w-0 flex-1 items-center gap-4 py-3.5 text-left"
        aria-label={`View logs of deployment from ${relativeTime(d.createdAt)}`}
      >
        <StatusDot info={info} className="size-2.5 shrink-0 [&>span]:size-2.5" />
        <div className="min-w-0 flex-1">
          <p className={cn('truncate', isCurrent ? 'text-[16px] font-semibold' : 'text-[14px] font-medium')}>
            {src.text || 'Deployment'}
          </p>
          <p className="mt-1 flex min-w-0 flex-wrap items-center gap-x-1.5 text-[12.5px] text-fg-muted">
            <span className={cn('font-medium', toneText[info.tone])}>{info.label}</span>
            <span aria-hidden>·</span>
            {src.sha && (
              <>
                <span className="inline-flex items-center gap-1 font-mono text-[12px]">
                  {src.icon}
                  {src.sha}
                </span>
                <span aria-hidden>·</span>
              </>
            )}
            <span className="first-letter:uppercase">{triggerName(d.trigger)}</span>
            <span aria-hidden> · </span>
            <time dateTime={d.createdAt} title={absoluteTime(d.createdAt)}>
              {relativeTime(d.createdAt)}
            </time>
            <span aria-hidden> · </span>
            {deploymentDuration(d)}
            {d.statusDetail && (d.status === 'failed' || d.status === 'crashed') && (
              <span className="text-danger"> · {d.statusDetail}</span>
            )}
          </p>
        </div>
      </button>
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton size="sm" label="Deployment actions" tooltip={false}>
            <Ellipsis className="size-4" />
          </IconButton>
        </MenuTrigger>
        <MenuContent
          onCloseAutoFocus={(e) => {
            if (openingDialog.current) e.preventDefault()
            openingDialog.current = false
          }}
        >
          <MenuItem icon={<ScrollText />} onSelect={onOpen}>
            View Logs
          </MenuItem>
          <MenuSeparator />
          <MenuItem icon={<RotateCcw />} onSelect={() => actions.redeploy(d, false)}>
            Redeploy
          </MenuItem>
          {!isCurrent && !isInProgress(d.status) && (
            <MenuItem icon={<Undo2 />} onSelect={() => actions.redeploy(d, true)}>
              Rollback to This Deployment
            </MenuItem>
          )}
          {isInProgress(d.status) && (
            <MenuItem icon={<Ban />} danger onSelect={() => actions.cancel(d)}>
              Cancel Deployment
            </MenuItem>
          )}
          {(d.status === 'active' || d.status === 'crashed') && (
            <MenuItem
              icon={<Square />}
              danger
              onSelect={() => {
                openingDialog.current = true
                setConfirmStop(true)
              }}
            >
              Stop deployment
            </MenuItem>
          )}
        </MenuContent>
      </MenuRoot>
      <ConfirmDialog
        open={confirmStop}
        onOpenChange={setConfirmStop}
        title="Stop this deployment?"
        description="The running containers are removed and the service goes offline until the next deploy."
        confirmLabel="Stop deployment"
        danger
        loading={actions.cancelPending}
        onConfirm={() => actions.cancel(d, () => setConfirmStop(false))}
      />
    </li>
  )
}

function DeploymentDetail({
  deploymentId,
  initial,
  isLatestActive,
  actions,
  onBack,
}: {
  deploymentId: string
  initial: Deployment | null
  isLatestActive: boolean
  actions: Actions
  onBack: () => void
}) {
  const { lines, deployment: live, state } = useDeploymentLogs(deploymentId)
  const d = live ?? initial
  const info = deploymentStatusInfo(d?.status)
  const src = d ? sourceSummary(d) : null
  const [confirmStop, setConfirmStop] = useState(false)

  return (
    <div className="flex h-full flex-col gap-4 px-7 pt-5 pb-6">
      <div className="flex items-center gap-2.5">
        <IconButton label="Back to deployments" onClick={onBack}>
          <ArrowLeft className="size-4" />
        </IconButton>
        <StatusBadge info={info} />
        {src && (
          <p className="flex min-w-0 flex-1 items-center gap-1.5 text-[13px]">
            {src.sha && <span className="font-mono text-xs text-fg-muted">{src.sha}</span>}
            <span className="truncate">{src.text}</span>
          </p>
        )}
        {d && (
          <div className="ml-auto flex shrink-0 gap-1.5">
            {isInProgress(d.status) ? (
              <Button size="sm" variant="outline" icon={<Ban className="size-3.5" />} loading={actions.cancelPending} onClick={() => actions.cancel(d)}>
                Cancel
              </Button>
            ) : (
              <>
                <Button size="sm" icon={<RotateCcw className="size-3.5" />} loading={actions.redeployPending} onClick={() => actions.redeploy(d, false)}>
                  Redeploy
                </Button>
                {!isLatestActive && d.status !== 'active' && (
                  <Button size="sm" icon={<Undo2 className="size-3.5" />} onClick={() => actions.redeploy(d, true)}>
                    Rollback
                  </Button>
                )}
                {(d.status === 'active' || d.status === 'crashed') && (
                  <Button size="sm" variant="outline" icon={<Square className="size-3.5" />} onClick={() => setConfirmStop(true)}>
                    Stop
                  </Button>
                )}
              </>
            )}
          </div>
        )}
      </div>
      {d?.statusDetail && (d.status === 'failed' || d.status === 'crashed' || d.status === 'cancelled') && (
        <ErrorState message={d.statusDetail} />
      )}
      <LogViewer
        lines={lines.map((l) => ({ key: String(l.seq), ts: l.ts, stream: l.stream, text: l.line }))}
        emptyText={state === 'ended' ? 'This deployment produced no logs.' : 'Waiting for logs…'}
        status={
          <>
            <span>
              {state === 'live' && d && isInProgress(d.status) && 'Streaming live'}
              {state === 'reconnecting' && 'Reconnecting…'}
              {state === 'error' && 'The log stream is unavailable.'}
              {state === 'ended' && 'Stream ended'}
              {state === 'connecting' && 'Connecting…'}
            </span>
            <span>
              {lines.length} lines{d ? ` · started ${relativeTime(d.createdAt)} · ${deploymentDuration(d)}` : ''}
            </span>
          </>
        }
      />
      {d && (
        <ConfirmDialog
          open={confirmStop}
          onOpenChange={setConfirmStop}
          title="Stop this deployment?"
          description="The running containers are removed and the service goes offline until the next deploy."
          confirmLabel="Stop deployment"
          danger
          loading={actions.cancelPending}
          onConfirm={() => actions.cancel(d, () => setConfirmStop(false))}
        />
      )}
    </div>
  )
}
