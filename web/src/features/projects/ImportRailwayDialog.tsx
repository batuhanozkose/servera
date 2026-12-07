import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ArrowLeft, Check, ExternalLink, Globe, HardDrive, KeyRound, ListChecks, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input, Select } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { ImportPlan, ImportServicePlan, RailwayProject } from '@/lib/types'

type Step = 'token' | 'project' | 'review'

const STEPS: Array<{ id: Step; label: string }> = [
  { id: 'token', label: 'Token' },
  { id: 'project', label: 'Project' },
  { id: 'review', label: 'Review' },
]

/**
 * Imports a Railway project: services, variables, domains and volumes are recreated in a new
 * Servera project. Nothing is deployed automatically.
 */
export function ImportRailwayDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [step, setStep] = useState<Step>('token')
  const [token, setToken] = useState('')
  const [projects, setProjects] = useState<RailwayProject[]>([])
  const [projectId, setProjectId] = useState('')
  const [deploy, setDeploy] = useState(true)
  const [copyData, setCopyData] = useState(false)
  const [environmentId, setEnvironmentId] = useState('')
  const [plan, setPlan] = useState<ImportPlan | null>(null)
  const qc = useQueryClient()
  const navigate = useNavigate()

  const reset = () => {
    setStep('token')
    setToken('')
    setProjects([])
    setProjectId('')
    setEnvironmentId('')
    setPlan(null)
  }

  const listProjects = useMutation({
    mutationFn: api.railwayProjects,
    meta: { silent: true },
    onSuccess: (ps) => {
      setProjects(ps)
      const first = ps[0]
      if (first) selectProject(first)
      setStep('project')
    },
  })
  const loadPlan = useMutation({
    mutationFn: api.railwayPlan,
    meta: { silent: true },
    onSuccess: (p) => {
      setPlan(p)
      setStep('review')
    },
  })
  const runImport = useMutation({
    mutationFn: api.railwayImport,
    meta: { silent: true },
    onSuccess: (res) => {
      // Problems found while creating (a taken domain, a port) were not in the reviewed plan.
      const before = new Set(plan?.services.flatMap((sv) => sv.warnings.map((w) => `${sv.name}: ${w}`)) ?? [])
      const added = res.plan.services
        .flatMap((sv) => sv.warnings.map((w) => `${sv.name}: ${w}`))
        .filter((w) => !before.has(w))
      if (added.length) {
        toast.warning(`Imported with ${pluralize(added.length, 'problem')}: ${added.join('; ')}`, { duration: 20000 })
      }
      if (res.copyingData?.length) {
        toast.info(`Copying data of ${res.copyingData.join(', ')} from Railway: see the database's deployment log`)
      }
      void qc.invalidateQueries({ queryKey: keys.projects })
      onOpenChange(false)
      reset()
      void navigate({
        to: '/projects/$projectId',
        params: { projectId: res.project.id },
        search: { env: res.environment.id },
      })
    },
  })

  function selectProject(p: RailwayProject) {
    setProjectId(p.id)
    const prod = p.environments.find((e) => e.name === 'production') ?? p.environments[0]
    setEnvironmentId(prod?.id ?? '')
  }

  const project = projects.find((p) => p.id === projectId)
  const request = { token, projectId, environmentId: environmentId || undefined }
  const importRequest = { ...request, deploy: deploy || copyData, copyData }
  const error = listProjects.error ?? loadPlan.error ?? runImport.error

  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o) reset()
        onOpenChange(o)
      }}
    >
      <DialogContent
        title="Import from Railway"
        description="Recreate a Railway project's services, variables, domains and volumes in Servera."
        size="xl"
      >
        <ol className="mb-5 flex items-center gap-2 text-xs" aria-label="Import steps">
          {STEPS.map((s, i) => {
            const idx = STEPS.findIndex((x) => x.id === step)
            const done = i < idx
            const current = i === idx
            return (
              <li key={s.id} className="flex items-center gap-2" aria-current={current ? 'step' : undefined}>
                {i > 0 && <span className="h-px w-6 bg-border" aria-hidden />}
                <span
                  className={cn(
                    'inline-flex size-5 items-center justify-center rounded-full border text-[11px] font-medium',
                    current && 'border-accent bg-accent text-accent-fg',
                    done && 'border-success/40 bg-success-soft text-success',
                    !current && !done && 'border-border text-fg-subtle',
                  )}
                >
                  {done ? <Check className="size-3" /> : i + 1}
                </span>
                <span className={current ? 'font-medium text-fg' : 'text-fg-muted'}>{s.label}</span>
              </li>
            )
          })}
        </ol>

        {step === 'token' && (
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              listProjects.mutate(token.trim())
            }}
          >
            <Field
              label="Railway API token"
              htmlFor="railway-token"
              hint={
                <>
                  Create an account or team token at{' '}
                  <a
                    href="https://railway.com/account/tokens"
                    target="_blank"
                    rel="noreferrer noopener"
                    className="inline-flex items-center gap-0.5 text-accent-text hover:underline"
                  >
                    railway.com/account/tokens
                    <ExternalLink className="size-3" />
                  </a>
                  . It is used only for this import and is never stored.
                </>
              }
            >
              <Input
                id="railway-token"
                type="password"
                autoComplete="off"
                autoFocus
                required
                spellCheck={false}
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
            </Field>
            {error && <ErrorState message={errorMessage(error)} />}
            <DialogFooter>
              <Button variant="ghost" onClick={() => onOpenChange(false)}>
                Cancel
              </Button>
              <Button
                type="submit"
                variant="primary"
                icon={<KeyRound className="size-4" />}
                loading={listProjects.isPending}
                disabled={!token.trim()}
              >
                Continue
              </Button>
            </DialogFooter>
          </form>
        )}

        {step === 'project' && (
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              loadPlan.mutate(request)
            }}
          >
            {projects.length === 0 ? (
              <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-[13px] text-fg-muted">
                This token has no access to any Railway project.
              </p>
            ) : (
              <fieldset className="flex flex-col gap-1.5">
                <legend className="mb-1.5 text-xs font-medium text-fg-muted">Project</legend>
                <div className="flex max-h-64 flex-col gap-1.5 overflow-y-auto pr-1">
                  {projects.map((p) => (
                    <label
                      key={p.id}
                      className={cn(
                        'flex cursor-pointer items-center gap-3 rounded-lg border px-3 py-2.5 transition-colors',
                        p.id === projectId ? 'border-accent bg-accent-soft' : 'border-border hover:bg-surface-2',
                      )}
                    >
                      <input
                        type="radio"
                        name="railway-project"
                        className="accent-[var(--accent)]"
                        checked={p.id === projectId}
                        onChange={() => selectProject(p)}
                      />
                      <span className="min-w-0 flex-1 truncate text-[13px] font-medium">{p.name}</span>
                      <span className="text-xs text-fg-muted">
                        {pluralize(p.services, 'service')} · {pluralize(p.environments.length, 'environment')}
                      </span>
                    </label>
                  ))}
                </div>
              </fieldset>
            )}
            {project && project.environments.length > 0 && (
              <Field label="Environment" htmlFor="railway-env" hint="One environment is imported as the new project's production environment.">
                <Select id="railway-env" value={environmentId} onChange={(e) => setEnvironmentId(e.target.value)}>
                  {project.environments.map((e) => (
                    <option key={e.id} value={e.id}>
                      {e.name}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            {error && <ErrorState message={errorMessage(error)} />}
            <DialogFooter>
              <Button variant="ghost" icon={<ArrowLeft className="size-4" />} onClick={() => setStep('token')}>
                Back
              </Button>
              <Button type="submit" variant="primary" loading={loadPlan.isPending} disabled={!projectId}>
                Review import
              </Button>
            </DialogFooter>
          </form>
        )}

        {step === 'review' && plan && (
          <div className="flex flex-col gap-4">
            <ImportPlanView plan={plan} />
            <label className="flex items-center gap-2 text-[13px]">
              <input type="checkbox" checked={deploy} onChange={(e) => setDeploy(e.target.checked)} />
              Deploy every service after the import (databases first)
            </label>
            {plan.services.some((s) => s.template === 'postgres' || s.template === 'mongo') && (
              <label className="flex items-start gap-2 text-[13px]">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={copyData}
                  onChange={(e) => setCopyData(e.target.checked)}
                />
                <span>
                  Copy the Postgres and MongoDB data too
                  <span className="block text-xs text-fg-muted">
                    Servera opens a temporary TCP proxy on the Railway database, copies the data over an encrypted
                    connection, and removes the proxy again. While it exists, the database is reachable from the
                    internet (password protected). Progress shows in each database's deployment log.
                  </span>
                </span>
              </label>
            )}
            {error && <ErrorState message={errorMessage(error)} />}
            <DialogFooter>
              <Button variant="ghost" icon={<ArrowLeft className="size-4" />} onClick={() => setStep('project')}>
                Back
              </Button>
              <Button variant="primary" loading={runImport.isPending} onClick={() => runImport.mutate(importRequest)}>
                {copyData ? 'Import, deploy and copy data:' : deploy ? 'Import and deploy' : 'Import'}{' '}
                {pluralize(plan.services.length, 'service')}
              </Button>
            </DialogFooter>
          </div>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

export function ImportPlanView({ plan }: { plan: ImportPlan }) {
  const warnings = plan.services.reduce((n, s) => n + s.warnings.length, 0)
  return (
    <div className="flex max-h-[52vh] flex-col gap-4 overflow-y-auto pr-1">
      <div className="flex flex-wrap items-center gap-2 text-[13px]">
        <span className="font-medium">{plan.projectName}</span>
        <Badge>{plan.environmentName}</Badge>
        <span className="text-fg-muted">
          {pluralize(plan.services.length, 'service')} · {pluralize(plan.sharedVariables.length, 'shared variable')}
        </span>
        {warnings > 0 && (
          <Badge tone="warning">
            <TriangleAlert className="size-3" /> {pluralize(warnings, 'warning')}
          </Badge>
        )}
      </div>

      <ul className="flex flex-col gap-2">
        {plan.services.map((s) => (
          <ImportServiceRow key={s.railwayId} svc={s} />
        ))}
      </ul>

      {plan.checklist.length > 0 && (
        <section className="rounded-lg border border-border bg-surface-2 p-3">
          <h3 className="mb-2 flex items-center gap-1.5 text-xs font-medium text-fg-muted">
            <ListChecks className="size-3.5" /> After the import
          </h3>
          <ul className="flex list-disc flex-col gap-1 pl-5 text-[13px] text-fg-muted">
            {plan.checklist.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
        </section>
      )}
      <p className="text-xs text-fg-subtle">Nothing is deployed automatically. Review each service, then deploy it.</p>
    </div>
  )
}

function ImportServiceRow({ svc }: { svc: ImportServicePlan }) {
  const src = svc.config.source
  const source =
    src.type === 'repo'
      ? `${src.repo ?? ''}${src.branch ? ` @ ${src.branch}` : ''}${src.rootDir ? ` · ${src.rootDir}` : ''}`
      : src.type === 'image'
        ? src.image
        : 'No source'
  const builder = src.type === 'repo' ? (svc.config.build.builder || 'railpack') : null
  return (
    <li className={cn('rounded-lg border bg-surface p-3', svc.warnings.length ? 'border-warning/40' : 'border-border')}>
      <div className="flex items-start gap-3">
        <ServiceIcon
          service={{ template: svc.template ?? '', icon: svc.template ?? '', kind: svc.kind }}
          source={svc.config.source}
          size="sm"
        />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[13px] font-medium">{svc.name}</span>
            <Badge>{svc.kind === 'database' ? (svc.template ?? 'database') : 'app'}</Badge>
            {builder && <Badge tone="info">{builder}</Badge>}
          </div>
          <p className="mt-0.5 truncate font-mono text-xs text-fg-muted" title={source}>
            {source}
          </p>
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-fg-muted">
            <span>{pluralize(svc.variables.length, 'variable')}</span>
            {svc.generateDomain && (
              <span className="inline-flex items-center gap-1">
                <Globe className="size-3" /> Generated domain{svc.domainPort ? ` → :${svc.domainPort}` : ''}
              </span>
            )}
            {svc.customDomains.map((d) => (
              <span key={d} className="inline-flex items-center gap-1">
                <Globe className="size-3" /> {d}
              </span>
            ))}
            {svc.volumeMount && (
              <span className="inline-flex items-center gap-1">
                <HardDrive className="size-3" /> {svc.volumeMount}
              </span>
            )}
          </div>
          {svc.warnings.length > 0 && (
            <ul className="mt-2 flex flex-col gap-1">
              {svc.warnings.map((w) => (
                <li key={w} className="flex items-start gap-1.5 text-xs text-warning">
                  <TriangleAlert className="mt-0.5 size-3 shrink-0" />
                  {w}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </li>
  )
}
