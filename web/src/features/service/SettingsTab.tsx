import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Globe, HardDrive, Network, Plus, Server, Sparkles, Trash2, Truck } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select, Switch } from '@/components/ui/Input'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { bytes, relativeTime } from '@/lib/format'
import { keys, useDomains, useNodes, usePutConfig, useServiceConfig, useTCPProxies, useUpdateService, useVolumes } from '@/lib/queries'
import type { Builder, RestartPolicy, ServiceConfig, SourceType } from '@/lib/types'
import { MonitorsSection } from './MonitorsSection'
import type { ServicePanelContext } from './ServicePanel'

export function SettingsTab({ ctx, onDeleted }: { ctx: ServicePanelContext; onDeleted: () => void }) {
  const { service } = ctx.node
  const config = useServiceConfig(service.id, ctx.environment.id)
  if (service.kind === 'bucket') {
    return (
      <div className="flex flex-col gap-9 px-7 pt-6 pb-24">
        <ServiceNameSection ctx={ctx} />
        <DangerZone ctx={ctx} onDeleted={onDeleted} />
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-9 px-7 pt-6 pb-24">
      <ServiceNameSection ctx={ctx} />
      <NodeSection ctx={ctx} />
      {config.isPending ? (
        <SkeletonRows rows={6} />
      ) : config.isError ? (
        <ErrorState message={errorMessage(config.error)} onRetry={() => void config.refetch()} />
      ) : (
        <ConfigForm key={JSON.stringify(config.data)} ctx={ctx} initial={config.data} />
      )}
      <DomainsSection ctx={ctx} />
      <TCPProxySection ctx={ctx} />
      <MonitorsSection ctx={ctx} />
      {ctx.node.service.kind === 'database' && <PasswordSection ctx={ctx} />}
      <VolumeSection ctx={ctx} />
      <DangerZone ctx={ctx} onDeleted={onDeleted} />
    </div>
  )
}

function Section({ title, description, children, id }: { title: string; description?: ReactNode; children: ReactNode; id?: string }) {
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3">
      <div className="px-1">
        <h3 id={id} className="text-[17px] font-semibold tracking-tight">
          {title}
        </h3>
        {description && <p className="mt-0.5 text-[13px] text-fg-muted">{description}</p>}
      </div>
      <div className="flex flex-col gap-4 rounded-[18px] bg-surface-2/60 p-5">{children}</div>
    </section>
  )
}

function ServiceNameSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const [name, setName] = useState(service.name)
  const update = useUpdateService(ctx.projectId)
  const dirty = name.trim() !== service.name && name.trim() !== ''
  return (
    <Section title="Service" id="settings-service">
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (dirty) update.mutate({ id: service.id, name: name.trim() }, { onSuccess: () => toast.success('Service renamed') })
        }}
      >
        <Field label="Name" htmlFor="svc-name" className="flex-1" hint={`Private hostname: ${service.slug}.servera.internal`}>
          <Input id="svc-name" maxLength={64} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Button type="submit" disabled={!dirty} loading={update.isPending} className="mb-[22px]">
          Rename
        </Button>
      </form>
    </Section>
  )
}

// ---- node ---------------------------------------------------------------------------------

function NodeSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service, deployment, volumes } = ctx.node
  const nodes = useNodes(10_000)
  const qc = useQueryClient()
  const [target, setTarget] = useState('')
  const [confirm, setConfirm] = useState(false)
  const move = useMutation({
    mutationFn: (nodeId: string) => api.moveService(service.id, ctx.environment.id, nodeId),
    meta: { silent: true },
    onSuccess: (res) => {
      setConfirm(false)
      setTarget('')
      toast.success(`Moving ${service.name} to ${res.node}`, { description: 'A new deployment starts there.' })
      void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, ctx.environment.id) })
      void qc.invalidateQueries({ queryKey: keys.serviceScoped(service.id, ctx.environment.id) })
      void qc.invalidateQueries({ queryKey: keys.nodes })
    },
    onError: (err) => {
      setConfirm(false)
      toast.error(errorMessage(err))
    },
  })

  const list = nodes.data ?? []
  const current = list.find((n) => n.id === deployment?.nodeId)
  const candidates = list.filter((n) => n.id !== current?.id && n.online && n.schedulable)
  const hasVolume = volumes.length > 0
  const isDatabase = service.kind === 'database'
  const targetNode = list.find((n) => n.id === target)
  if (nodes.isPending) return <Skeleton className="h-16 w-full" />
  if (list.length < 2 && current) {
    return (
      <Section title="Server" id="settings-node">
        <p className="flex items-center gap-2 text-[13px] text-fg-muted">
          <Server className="size-3.5" /> Runs on <span className="font-medium text-fg">{current.name}</span>, the only server.
        </p>
      </Section>
    )
  }

  return (
    <Section
      title="Server"
      id="settings-node"
      description={
        hasVolume
          ? 'The service stops, its data is copied to the other server over the private network and verified, then it starts there. Databases are backed up first. The old copy stays where it was.'
          : 'The service starts on the other server; traffic switches once it is healthy.'
      }
    >
      <div className="flex items-center gap-2 rounded-[12px] bg-surface px-3 py-2.5 text-[13px]">
        <Server className="size-3.5 text-fg-muted" />
        {current ? (
          <span>
            Runs on <span className="font-medium">{current.name}</span>
            {current.meshIndex != null && <span className="font-mono text-xs text-fg-muted"> · 10.127.0.{current.meshIndex}</span>}
            {!current.online && <span className="text-danger"> · offline</span>}
          </span>
        ) : (
          <span className="text-fg-muted">Not running on any node</span>
        )}
      </div>
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (target) setConfirm(true)
        }}
      >
        <Field label="Move to" htmlFor="move-node" className="flex-1" hint={candidates.length ? undefined : 'No other online, schedulable node.'}>
          <Select id="move-node" value={target} disabled={!candidates.length || move.isPending} onChange={(e) => setTarget(e.target.value)}>
            <option value="">Choose a node…</option>
            {candidates.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name} ({n.workloads} workloads)
              </option>
            ))}
          </Select>
        </Field>
        <Button type="submit" icon={<Truck className="size-3.5" />} disabled={!target} loading={move.isPending} className={candidates.length ? undefined : 'mb-[22px]'}>
          Move
        </Button>
      </form>
      {move.isPending && (
        <p className="text-xs text-fg-muted" role="status">
          {hasVolume
            ? 'Moving… The volume is being copied and verified. This can take a while for large databases; keep this panel open.'
            : 'Moving…'}
        </p>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => !move.isPending && setConfirm(o)}
        title={`Move ${service.name} to ${targetNode?.name ?? 'another node'}?`}
        description={
          hasVolume
            ? `${service.name} stops while its volume is copied${isDatabase ? ' (after a backup)' : ''}, then starts on ${targetNode?.name}. The old copy stays on ${current?.name ?? 'the previous node'}.`
            : `${service.name} is redeployed on ${targetNode?.name}.`
        }
        confirmLabel="Move service"
        loading={move.isPending}
        onConfirm={() => target && move.mutate(target)}
      />
    </Section>
  )
}

// ---- config ------------------------------------------------------------------------------

function num(v: string): number | undefined {
  if (v.trim() === '') return undefined
  const n = Number(v)
  return Number.isFinite(n) ? n : undefined
}

function str(v: string): string | undefined {
  return v.trim() === '' ? undefined : v
}

/** Drops empty optional fields so the stored config stays minimal. */
function normalize(c: ServiceConfig): ServiceConfig {
  const isRepo = c.source.type === 'repo'
  return {
    source: {
      type: c.source.type,
      ...(isRepo
        ? {
            repo: str(c.source.repo ?? ''),
            branch: str(c.source.branch ?? ''),
            rootDir: str(c.source.rootDir ?? ''),
            watchPaths: c.source.watchPaths?.length ? c.source.watchPaths : undefined,
          }
        : { image: str(c.source.image ?? '') }),
      autoDeploy: isRepo ? c.source.autoDeploy : false,
    },
    build: isRepo
      ? {
          builder: c.build.builder || undefined,
          dockerfilePath: str(c.build.dockerfilePath ?? ''),
          buildCommand: str(c.build.buildCommand ?? ''),
        }
      : {},
    deploy: {
      ...c.deploy,
      startCommand: str(c.deploy.startCommand ?? ''),
      preDeployCommand: str(c.deploy.preDeployCommand ?? ''),
      healthcheckPath: str(c.deploy.healthcheckPath ?? ''),
      cronSchedule: str(c.deploy.cronSchedule ?? ''),
      restartPolicy: c.deploy.restartPolicy || undefined,
      resources: { cpus: c.deploy.resources.cpus || undefined, memoryMB: c.deploy.resources.memoryMB || undefined },
    },
    networking: { port: c.networking.port || undefined },
    backup: { schedule: str(c.backup.schedule ?? ''), retentionDays: c.backup.retentionDays || undefined },
  }
}

function ConfigForm({ ctx, initial }: { ctx: ServicePanelContext; initial: ServiceConfig }) {
  const { service } = ctx.node
  const isDatabase = service.kind === 'database'
  const [c, setC] = useState<ServiceConfig>(() => ({
    ...initial,
    source: { ...initial.source },
    build: { ...initial.build },
    deploy: { ...initial.deploy, resources: { ...(initial.deploy.resources ?? {}) } },
    networking: { ...initial.networking },
    backup: { ...initial.backup },
  }))
  const put = usePutConfig(ctx.projectId, service.id, ctx.environment.id)
  const dirty = JSON.stringify(normalize(c)) !== JSON.stringify(normalize(initial))
  const isRepo = c.source.type === 'repo'

  const set = <K extends keyof ServiceConfig>(section: K, patch: Partial<ServiceConfig[K]>) =>
    setC((prev) => ({ ...prev, [section]: { ...prev[section], ...patch } }))
  const setRes = (patch: Partial<ServiceConfig['deploy']['resources']>) =>
    setC((prev) => ({ ...prev, deploy: { ...prev.deploy, resources: { ...prev.deploy.resources, ...patch } } }))

  return (
    <form
      className="flex flex-col gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        put.mutate(normalize(c), {
          onSuccess: () => {
            toast.success('Settings saved')
            ctx.markPending()
          },
        })
      }}
    >
      <Section title="Source" id="settings-source" description="Where the code or image comes from.">
        <div className="grid grid-cols-2 gap-3">
          <Field label="Source type" htmlFor="src-type">
            <Select
              id="src-type"
              value={c.source.type}
              disabled={isDatabase}
              onChange={(e) => set('source', { type: e.target.value as SourceType })}
            >
              <option value="repo">GitHub repository</option>
              <option value="image">Docker image</option>
              {c.source.type === '' && <option value="">Not connected</option>}
            </Select>
          </Field>
          {isRepo ? (
            <Field label="Repository" htmlFor="src-repo" hint="owner/name or https URL">
              <Input id="src-repo" spellCheck={false} value={c.source.repo ?? ''} onChange={(e) => set('source', { repo: e.target.value })} />
            </Field>
          ) : (
            <Field label="Image" htmlFor="src-image">
              <Input id="src-image" spellCheck={false} value={c.source.image ?? ''} onChange={(e) => set('source', { image: e.target.value })} />
            </Field>
          )}
          {isRepo && (
            <>
              <Field label="Branch" htmlFor="src-branch" hint="Default branch if empty.">
                <Input id="src-branch" spellCheck={false} value={c.source.branch ?? ''} onChange={(e) => set('source', { branch: e.target.value })} />
              </Field>
              <Field label="Root directory" htmlFor="src-root" hint="For monorepos.">
                <Input id="src-root" spellCheck={false} placeholder="/" value={c.source.rootDir ?? ''} onChange={(e) => set('source', { rootDir: e.target.value })} />
              </Field>
              <Field label="Watch paths" htmlFor="src-watch" hint="Comma-separated globs; only deploy when they change." className="col-span-2">
                <Input
                  id="src-watch"
                  spellCheck={false}
                  placeholder="apps/api/**, packages/shared/**"
                  value={(c.source.watchPaths ?? []).join(', ')}
                  onChange={(e) =>
                    set('source', { watchPaths: e.target.value.split(',').map((s) => s.trim()).filter(Boolean) })
                  }
                />
              </Field>
              <div className="col-span-2 flex items-center justify-between rounded-[12px] bg-surface px-3 py-2.5">
                <div>
                  <p className="text-[13px] font-medium">Auto deploy</p>
                  <p className="text-xs text-fg-muted">Deploy automatically when the branch receives a push.</p>
                </div>
                <Switch label="Auto deploy" checked={c.source.autoDeploy} onChange={(v) => set('source', { autoDeploy: v })} />
              </div>
            </>
          )}
        </div>
      </Section>

      {isRepo && (
        <Section title="Build" id="settings-build" description="Railpack detects the language and builds without a Dockerfile.">
          <div className="grid grid-cols-2 gap-3">
            <Field label="Builder" htmlFor="b-builder">
              <Select id="b-builder" value={c.build.builder ?? ''} onChange={(e) => set('build', { builder: e.target.value as Builder | '' })}>
                <option value="">Automatic (Dockerfile if present, else Railpack)</option>
                <option value="railpack">Railpack</option>
                <option value="dockerfile">Dockerfile</option>
              </Select>
            </Field>
            {c.build.builder === 'dockerfile' ? (
              <Field label="Dockerfile path" htmlFor="b-dockerfile">
                <Input id="b-dockerfile" spellCheck={false} placeholder="Dockerfile" value={c.build.dockerfilePath ?? ''} onChange={(e) => set('build', { dockerfilePath: e.target.value })} />
              </Field>
            ) : (
              <Field label="Build command" htmlFor="b-cmd" hint="Overrides the detected build command.">
                <Input id="b-cmd" spellCheck={false} className="font-mono" value={c.build.buildCommand ?? ''} onChange={(e) => set('build', { buildCommand: e.target.value })} />
              </Field>
            )}
          </div>
        </Section>
      )}

      <Section title="Deploy" id="settings-deploy">
        <div className="grid grid-cols-2 gap-3">
          <Field label="Start command" htmlFor="d-start" className="col-span-2">
            <Input id="d-start" spellCheck={false} className="font-mono" value={c.deploy.startCommand ?? ''} onChange={(e) => set('deploy', { startCommand: e.target.value })} />
          </Field>
          <Field label="Pre-deploy command" htmlFor="d-pre" className="col-span-2" hint="Runs once before the new version starts, e.g. database migrations.">
            <Input id="d-pre" spellCheck={false} className="font-mono" value={c.deploy.preDeployCommand ?? ''} onChange={(e) => set('deploy', { preDeployCommand: e.target.value })} />
          </Field>
          <Field label="Healthcheck path" htmlFor="d-hc" hint="Traffic switches once it returns 2xx.">
            <Input id="d-hc" spellCheck={false} placeholder="/health" value={c.deploy.healthcheckPath ?? ''} onChange={(e) => set('deploy', { healthcheckPath: e.target.value })} />
          </Field>
          <Field label="Healthcheck timeout (s)" htmlFor="d-hct">
            <Input id="d-hct" type="number" min={1} placeholder="300" value={c.deploy.healthcheckTimeout ?? ''} onChange={(e) => set('deploy', { healthcheckTimeout: num(e.target.value) })} />
          </Field>
          <Field label="Restart policy" htmlFor="d-rp">
            <Select id="d-rp" value={c.deploy.restartPolicy ?? ''} onChange={(e) => set('deploy', { restartPolicy: e.target.value as RestartPolicy | '' })}>
              <option value="">Default (on failure)</option>
              <option value="on-failure">On failure</option>
              <option value="always">Always</option>
              <option value="never">Never</option>
            </Select>
          </Field>
          <Field label="Max restarts" htmlFor="d-mr" hint="For on-failure.">
            <Input id="d-mr" type="number" min={0} placeholder="10" value={c.deploy.maxRestarts ?? ''} onChange={(e) => set('deploy', { maxRestarts: num(e.target.value) })} />
          </Field>
          <Field label="Replicas" htmlFor="d-rep">
            <Input id="d-rep" type="number" min={1} max={50} placeholder="1" value={c.deploy.replicas ?? ''} onChange={(e) => set('deploy', { replicas: num(e.target.value) })} />
          </Field>
          <Field label="Cron schedule" htmlFor="d-cron" hint="Run as a cron job instead of a long-running service.">
            <Input id="d-cron" spellCheck={false} className="font-mono" placeholder="*/15 * * * *" value={c.deploy.cronSchedule ?? ''} onChange={(e) => set('deploy', { cronSchedule: e.target.value })} />
          </Field>
          <Field label="CPU limit (vCPU)" htmlFor="d-cpu" hint="Empty for no limit.">
            <Input id="d-cpu" type="number" min={0} step={0.25} value={c.deploy.resources.cpus ?? ''} onChange={(e) => setRes({ cpus: num(e.target.value) })} />
          </Field>
          <Field label="Memory limit (MB)" htmlFor="d-mem" hint="Empty for no limit.">
            <Input id="d-mem" type="number" min={0} step={64} value={c.deploy.resources.memoryMB ?? ''} onChange={(e) => setRes({ memoryMB: num(e.target.value) })} />
          </Field>
        </div>
      </Section>

      <Section title="Networking" id="settings-networking">
        <Field label="Port" htmlFor="n-port" hint="The port your app listens on. If empty, a PORT variable is injected and used." className="max-w-xs">
          <Input id="n-port" type="number" min={1} max={65535} value={c.networking.port ?? ''} onChange={(e) => set('networking', { port: num(e.target.value) })} />
        </Field>
      </Section>

      {isDatabase && (
        <Section title="Backups" id="settings-backups" description="Scheduled logical backups of the database.">
          <div className="grid grid-cols-2 gap-3">
            <Field label="Schedule (cron)" htmlFor="bk-s" hint="Empty disables scheduled backups.">
              <Input id="bk-s" spellCheck={false} className="font-mono" placeholder="17 3 * * *" value={c.backup.schedule ?? ''} onChange={(e) => set('backup', { schedule: e.target.value })} />
            </Field>
            <Field label="Retention (days)" htmlFor="bk-r">
              <Input id="bk-r" type="number" min={1} placeholder="14" value={c.backup.retentionDays ?? ''} onChange={(e) => set('backup', { retentionDays: num(e.target.value) })} />
            </Field>
          </div>
        </Section>
      )}

      {(dirty || put.isPending) && (
        <div className="sticky bottom-4 z-10 flex items-center justify-between gap-3 rounded-[16px] bg-material px-4 py-2.5 shadow-pop backdrop-blur-xl [box-shadow:0_0_0_0.5px_var(--border-strong),0_16px_40px_-12px_rgb(0_0_0/0.4)]">
          <span className="text-[13px]">Unsaved changes. They apply on the next deploy.</span>
          <div className="flex gap-2">
            <Button size="sm" variant="ghost" onClick={() => setC(initial)} disabled={put.isPending}>
              Discard
            </Button>
            <Button size="sm" type="submit" variant="primary" loading={put.isPending}>
              Save Changes
            </Button>
          </div>
        </div>
      )}
    </form>
  )
}

// ---- domains -----------------------------------------------------------------------------

function DomainsSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const domains = useDomains(service.id, envId)
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [hostname, setHostname] = useState('')
  const [port, setPort] = useState('')
  const [toDelete, setToDelete] = useState<string | null>(null)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.domains(service.id, envId) })
    void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, envId) })
  }
  const create = useMutation({
    mutationFn: (input: { hostname?: string; targetPort?: number }) => api.createDomain(service.id, envId, input),
    onSuccess: (d) => {
      toast.success(`${d.hostname} added`)
      setAdding(false)
      setHostname('')
      setPort('')
      refresh()
    },
  })
  const del = useMutation({
    mutationFn: api.deleteDomain,
    onSuccess: () => {
      setToDelete(null)
      toast.success('Domain removed')
      refresh()
    },
  })
  const hasGenerated = domains.data?.some((d) => d.kind === 'generated')

  return (
    <Section title="Domains" id="settings-domains" description="Public hostnames routed to this service over HTTPS.">
      {domains.isPending ? (
        <Skeleton className="h-11 w-full" />
      ) : domains.isError ? (
        <ErrorState message={errorMessage(domains.error)} />
      ) : (
        <>
          {domains.data.length > 0 && (
            <ul className="divide-y divide-border rounded-[12px] bg-surface">
              {domains.data.map((d) => (
                <li key={d.id} className="flex items-center gap-2 px-3 py-2">
                  <Globe className="size-3.5 shrink-0 text-fg-muted" aria-hidden />
                  <a
                    href={`${d.hostname.endsWith('.localhost') ? 'http' : 'https'}://${d.hostname}`}
                    target="_blank"
                    rel="noreferrer noopener"
                    className="inline-flex min-w-0 items-center gap-1 truncate text-[13px] hover:underline"
                  >
                    <span className="truncate">{d.hostname}</span>
                    <ExternalLink className="size-3 shrink-0 text-fg-subtle" />
                  </a>
                  <Badge>{d.kind}</Badge>
                  {d.targetPort && <Badge>port {d.targetPort}</Badge>}
                  {d.status !== 'active' && <Badge tone="warning">{d.status}</Badge>}
                  <span className="ml-auto flex items-center">
                    <CopyButton value={d.hostname} label="Copy hostname" />
                    <IconButton size="sm" label={`Remove ${d.hostname}`} onClick={() => setToDelete(d.id)}>
                      <Trash2 className="size-3.5" />
                    </IconButton>
                  </span>
                </li>
              ))}
            </ul>
          )}
          {adding ? (
            <form
              className="flex flex-col gap-3 rounded-[12px] bg-surface p-3"
              onSubmit={(e) => {
                e.preventDefault()
                create.mutate({ hostname: hostname.trim(), targetPort: num(port) })
              }}
            >
              <div className="grid grid-cols-[1fr_140px] gap-3">
                <Field label="Hostname" htmlFor="dom-host" hint="Point a CNAME or A record at this server first.">
                  <Input id="dom-host" autoFocus required spellCheck={false} placeholder="app.example.com" value={hostname} onChange={(e) => setHostname(e.target.value)} />
                </Field>
                <Field label="Target port" htmlFor="dom-port" hint="Optional.">
                  <Input id="dom-port" type="number" min={1} max={65535} value={port} onChange={(e) => setPort(e.target.value)} />
                </Field>
              </div>
              <div className="flex justify-end gap-2">
                <Button size="sm" variant="ghost" onClick={() => setAdding(false)}>
                  Cancel
                </Button>
                <Button size="sm" type="submit" variant="primary" loading={create.isPending} disabled={!hostname.trim()}>
                  Add Domain
                </Button>
              </div>
            </form>
          ) : (
            <div className="flex gap-2">
              <Button
                icon={<Sparkles className="size-3.5" />}
                loading={create.isPending && !create.variables?.hostname}
                disabled={hasGenerated}
                title={hasGenerated ? 'This service already has a generated domain' : undefined}
                onClick={() => create.mutate({})}
              >
                Generate domain
              </Button>
              <Button icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
                Custom Domain
              </Button>
            </div>
          )}
        </>
      )}
      <ConfirmDialog
        open={toDelete !== null}
        onOpenChange={(o) => !o && setToDelete(null)}
        title="Remove this domain?"
        description="The hostname stops routing to the service immediately."
        confirmLabel="Remove domain"
        danger
        loading={del.isPending}
        onConfirm={() => toDelete && del.mutate(toDelete)}
      />
    </Section>
  )
}

// ---- TCP proxy ----------------------------------------------------------------------------

function TCPProxySection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const proxies = useTCPProxies(service.id, envId)
  const qc = useQueryClient()
  const isDatabase = service.kind === 'database'
  const [adding, setAdding] = useState(false)
  const [port, setPort] = useState('')
  const [toDelete, setToDelete] = useState<string | null>(null)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.tcpProxies(service.id, envId) })
    void qc.invalidateQueries({ queryKey: ['service', service.id, envId] })
  }
  const create = useMutation({
    mutationFn: (applicationPort?: number) => api.createTCPProxy(service.id, envId, applicationPort),
    onSuccess: (p) => {
      toast.success(`Listening on ${p.domain}:${p.publicPort}`)
      setAdding(false)
      setPort('')
      refresh()
    },
  })
  const del = useMutation({
    mutationFn: api.deleteTCPProxy,
    onSuccess: () => {
      setToDelete(null)
      toast.success('TCP proxy removed')
      refresh()
    },
  })

  return (
    <Section
      title="TCP proxy"
      id="settings-tcp-proxy"
      description={
        isDatabase
          ? 'Connect to this database from outside Servera (local tools, other hosts). Adds a *_PUBLIC_URL variable. Anyone who has the password can connect, so keep it strong.'
          : 'Expose a raw TCP port of this service on a public port.'
      }
    >
      {proxies.isPending ? (
        <Skeleton className="h-11 w-full" />
      ) : proxies.isError ? (
        <ErrorState message={errorMessage(proxies.error)} />
      ) : (
        <>
          {proxies.data.length > 0 && (
            <ul className="divide-y divide-border rounded-[12px] bg-surface">
              {proxies.data.map((p) => (
                <li key={p.id} className="flex items-center gap-2 px-3 py-2">
                  <Network className="size-3.5 shrink-0 text-fg-muted" aria-hidden />
                  <span className="truncate font-mono text-[13px]">
                    {p.domain}:{p.publicPort}
                  </span>
                  <Badge>→ port {p.applicationPort}</Badge>
                  <span className="ml-auto flex items-center">
                    <CopyButton value={`${p.domain}:${p.publicPort}`} label="Copy address" />
                    <IconButton size="sm" label={`Remove ${p.domain}:${p.publicPort}`} onClick={() => setToDelete(p.id)}>
                      <Trash2 className="size-3.5" />
                    </IconButton>
                  </span>
                </li>
              ))}
            </ul>
          )}
          {adding ? (
            <form
              className="flex items-end gap-3 rounded-[12px] bg-surface p-3"
              onSubmit={(e) => {
                e.preventDefault()
                create.mutate(num(port))
              }}
            >
              <Field label="Application port" htmlFor="tcp-port" hint="The port the service listens on.">
                <Input id="tcp-port" type="number" min={1} max={65535} autoFocus required value={port} onChange={(e) => setPort(e.target.value)} />
              </Field>
              <Button size="sm" variant="ghost" onClick={() => setAdding(false)}>
                Cancel
              </Button>
              <Button size="sm" type="submit" variant="primary" loading={create.isPending}>
                Create
              </Button>
            </form>
          ) : (
            proxies.data.length === 0 || !isDatabase ? (
              <div>
                <Button
                  icon={<Plus className="size-3.5" />}
                  loading={create.isPending}
                  onClick={() => (isDatabase ? create.mutate(undefined) : setAdding(true))}
                >
                  {isDatabase ? 'Enable public access' : 'Add TCP proxy'}
                </Button>
              </div>
            ) : null
          )}
        </>
      )}
      <ConfirmDialog
        open={toDelete !== null}
        onOpenChange={(o) => !o && setToDelete(null)}
        title="Remove this TCP proxy?"
        description="Clients connected through the public port lose access. Services that use the public URL keep the old value until they are redeployed."
        confirmLabel="Remove TCP proxy"
        danger
        loading={del.isPending}
        onConfirm={() => toDelete && del.mutate(toDelete)}
      />
    </Section>
  )
}

// ---- volume -------------------------------------------------------------------------------

function VolumeSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const volumes = useVolumes(service.id, envId)
  const qc = useQueryClient()
  const [mountPath, setMountPath] = useState('')
  const [adding, setAdding] = useState(false)
  const create = useMutation({
    mutationFn: () => api.createVolume(service.id, envId, mountPath.trim()),
    onSuccess: () => {
      toast.success('Volume added')
      setAdding(false)
      void qc.invalidateQueries({ queryKey: keys.volumes(service.id, envId) })
      void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, envId) })
      ctx.markPending()
    },
  })
  const volume = volumes.data?.[0]
  return (
    <Section title="Volume" id="settings-volume" description="Persistent storage that survives deploys and restarts.">
      {volumes.isPending ? (
        <Skeleton className="h-14 w-full" />
      ) : volume ? (
        <div className="flex items-center gap-3 rounded-[12px] bg-surface px-3 py-2.5">
          <HardDrive className="size-4 text-fg-muted" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="font-mono text-[13px]">{volume.mountPath}</p>
            <p className="text-xs text-fg-muted">
              {volume.name} · {volume.usedBytes ? `${bytes(volume.usedBytes)} used` : 'usage not reported yet'} · created{' '}
              {relativeTime(volume.createdAt)}
            </p>
          </div>
        </div>
      ) : adding ? (
        <form
          className="flex items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          <Field label="Mount path" htmlFor="vol-path" className="flex-1" hint="Absolute path inside the container.">
            <Input id="vol-path" autoFocus required spellCheck={false} placeholder="/data" value={mountPath} onChange={(e) => setMountPath(e.target.value)} />
          </Field>
          <div className="mb-[22px] flex gap-2">
            <Button variant="ghost" onClick={() => setAdding(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={create.isPending} disabled={!mountPath.startsWith('/')}>
              Add Volume
            </Button>
          </div>
        </form>
      ) : (
        <div>
          <Button icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            Add Volume
          </Button>
        </div>
      )}
    </Section>
  )
}

// ---- danger zone --------------------------------------------------------------------------

function DangerZone({ ctx, onDeleted }: { ctx: ServicePanelContext; onDeleted: () => void }) {
  const { service } = ctx.node
  const isDatabase = service.kind === 'database'
  const [open, setOpen] = useState(false)
  const qc = useQueryClient()
  const del = useMutation({
    mutationFn: () => api.deleteService(service.id, service.name),
    onSuccess: () => {
      setOpen(false)
      toast.success(`${service.name} deleted`)
      onDeleted()
      void qc.invalidateQueries({ queryKey: ['canvas', ctx.projectId] })
      void qc.invalidateQueries({ queryKey: keys.projects })
    },
  })
  return (
    <section aria-labelledby="settings-danger" className="flex flex-col gap-3">
      <h3 id="settings-danger" className="px-1 text-[17px] font-semibold tracking-tight">
        Danger Zone
      </h3>
      <div className="flex items-center gap-6 rounded-[18px] bg-surface-2/60 p-5">
        <div className="min-w-0 flex-1">
          <p className="text-[14px] font-semibold">Delete this service</p>
          <p className="mt-1 text-[13px] leading-relaxed text-fg-muted">
            Stops the service in every environment and removes it from the project.
            {isDatabase &&
              ' A final backup of the database is taken in every environment where it runs; if a backup fails, nothing is deleted.'}
          </p>
        </div>
        <Button variant="danger" className="shrink-0" onClick={() => setOpen(true)}>
          Delete Service
        </Button>
      </div>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`Delete ${service.name}?`}
        description={
          isDatabase
            ? 'A final backup is taken first. Deleting can take a while for large databases.'
            : 'Running deployments are stopped in every environment.'
        }
        confirmLabel="Delete service"
        confirmText={service.name}
        danger
        loading={del.isPending}
        onConfirm={() => del.mutate()}
      />
    </section>
  )
}

// ---- database password ---------------------------------------------------------------------

function PasswordSection({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const key = ['service', service.id, envId, 'password-rotation']
  const rotation = useQuery({
    queryKey: key,
    queryFn: () => api.passwordRotation(service.id, envId).catch(() => null),
    refetchInterval: (q) => (q.state.data?.status === 'running' ? 1500 : false),
  })
  const reset = useMutation({
    mutationFn: () => api.resetDatabasePassword(service.id, envId),
    onSuccess: () => {
      setOpen(false)
      void qc.invalidateQueries({ queryKey: key })
    },
  })
  const r = rotation.data
  return (
    <Section
      title="Password"
      id="settings-password"
      description="Generate a new password, apply it inside the database, update the variables that hold it and redeploy the database and every service that uses it."
    >
      {r && (
        <div className="rounded-[12px] bg-surface p-3 text-[13px]">
          <div className="flex items-center gap-2">
            <span className="font-medium">Last rotation</span>
            <Badge tone={r.status === 'failed' ? 'danger' : r.status === 'running' ? 'info' : 'success'}>{r.status}</Badge>
            <span className="text-xs text-fg-subtle">{relativeTime(r.startedAt)}</span>
          </div>
          <ul className="mt-1.5 list-disc pl-5 text-xs text-fg-muted">
            {r.steps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
          {r.error && <p className="mt-1.5 text-xs text-danger">{r.error}</p>}
        </div>
      )}
      <div>
        <Button onClick={() => setOpen(true)} disabled={r?.status === 'running' || ctx.node.deployment?.status !== 'active'}>
          Reset Password
        </Button>
      </div>
      {reset.error && <ErrorState message={errorMessage(reset.error)} />}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`Reset the password of ${service.name}?`}
        description="Open connections keep working. Services that connect with the old password are redeployed with the new one; until their redeploy finishes (usually under a minute) new connections from them fail. Clients outside Servera need the new password from the variables."
        confirmLabel="Reset password"
        danger
        loading={reset.isPending}
        onConfirm={() => reset.mutate()}
      />
    </Section>
  )
}
