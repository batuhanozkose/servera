import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { Switch } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { keyNote, SOURCES } from '@/features/railway/sources'
import { TokenField } from '@/features/railway/TokenField'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { cloudflareQuery, keys } from '@/lib/queries'
import { names } from '@/features/railway/whatComes'
import type { CloudflareRecord, CutoverPlan, Migration, MigrationEnv, UUID } from '@/lib/types'
import { lastCopyTook, pausesAtFirst, reviewed, stepsOfAll, together, type SwitchStep } from './migration'

/** An environment that a switch can move. */
export interface Target {
  id: UUID
  name: string
  env: MigrationEnv
  /** It leads visitors here. Without a domain there are none, and it brings the data once more. */
  leads: boolean
  /** Services that do not answer here yet: it is left out at first. */
  unwell?: string[]
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: UUID
  /** The environments it can move, the one in view first. */
  targets: Target[]
  /** The move has several environments, so one alone is named. */
  several: boolean
  /** It runs from now on. */
  onDone: () => void
  /** It runs, and waits for the command of the copy. */
  onCommand: () => void
}

/**
 * The switch before it happens (ADR 0025): what will be done, in order, with every record it changes, for
 * all environments of the move that are not here yet. It runs on the server; the panel follows it.
 */
export function SwitchDialog({ open, onOpenChange, several, targets: now, ...rest }: Props) {
  // What it has started is no longer among them, so they stand still while it works and while it leaves.
  const [targets, setTargets] = useState(now)
  const [working, setWorking] = useState(false)
  if (open && !working && targets !== now) setTargets(now)
  if (!open && working) setWorking(false)
  const where = several && targets.length === 1 ? ` ${targets[0].name}` : ''
  const leads = targets.some((t) => t.leads)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={leads ? `Switch${where} to Servera` : `Copy${where ? `${where}’s` : ' the'} Data a Last Time`}>
        <Plan {...rest} open={open} targets={targets} leads={leads} onWorking={setWorking} onCancel={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

type PlanProps = Omit<Props, 'onOpenChange' | 'several'> & {
  leads: boolean
  onWorking: (working: boolean) => void
  onCancel: () => void
}

/** Mounted with each opening, so what was typed and chosen starts afresh. */
function Plan({ open, projectId, targets, leads, onWorking, onDone, onCommand, onCancel }: PlanProps) {
  const qc = useQueryClient()
  const read = useQueries({
    queries: targets.map((t) => ({
      queryKey: keys.cutoverPlan(projectId, t.id),
      queryFn: () => api.cutoverPlan(projectId, t.id),
      staleTime: 0,
      gcTime: 0,
      // What stands in the way ends by itself.
      refetchInterval: (q: { state: { data?: CutoverPlan } }) => (q.state.data?.blocker ? 3000 : (false as const)),
    })),
  })
  const again = () => read.forEach((q) => void q.refetch())
  const wrong = read.find((q) => q.isError)
  const pending = read.some((q) => q.isPending)
  // Which ones go is settled as each comes into the list: after that only a person turns one on, so nothing moves
  // that was not looked at.
  const [picked, setPicked] = useState<Record<UUID, boolean>>({})
  const alone = targets.length === 1
  // Once there was a choice it stays one, also when the others are gone from it meanwhile.
  const [choice, setChoice] = useState(!alone)
  if (!alone && !choice) setChoice(true)
  const free = !pending && read.some((q) => !q.data?.blocker)
  const settled = targets.flatMap((t, i): [UUID, boolean][] => {
    if (!(t.id in picked)) return [[t.id, !t.unwell?.length]]
    return choice && free && picked[t.id] && read[i].data?.blocker ? [[t.id, false]] : []
  })
  if (settled.length > 0) setPicked({ ...picked, ...Object.fromEntries(settled) })
  const going = targets.flatMap((t, i) => {
    const plan = read[i].data
    return plan && !plan.blocker && (!choice || picked[t.id]) ? [{ ...t, plan }] : []
  })
  // Nothing can go while each of them has something in its way.
  const blocker = !pending && read.every((q) => q.data?.blocker) ? read[0]?.data?.blocker : undefined
  const p = pending ? undefined : together(going.map((g) => g.plan))
  const [chosen, setChosen] = useState<boolean>()
  const [token, setToken] = useState('')
  const [copy, setCopy] = useState(true)
  const source = read[0]?.data?.source
  const dokploy = p?.source === 'dokploy'
  // Each environment starts with what is best for it.
  const parts = going.map((g) => ({ ...g, pause: g.plan.apps.length > 0 && (chosen ?? pausesAtFirst(g.plan, copy)) }))
  const pause = parts.some((g) => g.pause)
  const took = going.flatMap((g) => lastCopyTook(g.env, g.plan.source) ?? [])
  const steps = stepsOfAll(parts, took.length > 0 ? Math.max(...took) : undefined, copy)
  // What an earlier try could not start again needs the key too.
  const needsToken = !!p && !p.hasToken && (pause || (dokploy ? going.some((g) => g.env.cutover?.stopped.length) : p.databases.length > 0))
  const chooseCopy = (on: boolean) => {
    setCopy(on)
    // Without a copy a pause saves nothing, so it goes off too; it can still be turned on.
    if (chosen) setChosen(undefined)
  }
  const toggles = { pause: setChosen, ...(dokploy && p.copied && { copy: chooseCopy }) } as Partial<Record<SwitchStep['id'], (on: boolean) => void>>

  // Each environment is a switch of its own. One that does not start leaves those before it running, and is named.
  const [refused, setRefused] = useState<string>()
  // Once the dialog is left, the run it was left with starts nothing new, also when it is opened again.
  const run = useRef({ left: false })
  useEffect(() => {
    if (!open) return
    return () => void (run.current.left = true)
  }, [open])
  const start = useMutation({
    mutationFn: async () => {
      let m: Migration | undefined
      const mine = { left: false }
      run.current = mine
      onWorking(true)
      try {
        for (const { id, name, plan, pause } of parts) {
          if (mine.left) break
          setRefused(targets.length > 1 ? name : undefined)
          m = await api.startCutover(projectId, id, { pause, skipCopy: !copy || undefined, hashes: reviewed(plan), token: token.trim() || undefined })
        }
      } finally {
        if (m) qc.setQueryData(keys.migration(projectId), m)
      }
    },
    // The dialog says a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      if (run.current.left) return
      if (steps.some((s) => s.id === 'command')) onCommand()
      else onDone()
    },
    onError: (e) => {
      if (run.current.left) return void toast.error(errorMessage(e))
      onWorking(false)
      if (isApiError(e) && e.status === 409) again()
    },
  })
  // Under the records of several environments nobody would see it.
  const alert = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (start.error) alert.current?.scrollIntoView({ block: 'end' })
  }, [start.error])

  return (
    <Form onSend={() => start.mutate()}>
      {wrong ? (
        <ErrorState message={errorMessage(wrong.error)} onRetry={again} />
      ) : pending ? (
        <SkeletonRows rows={4} />
      ) : blocker ? (
        <p role="status" className="text-body text-fg-muted">
          {blocker}
        </p>
      ) : (
        <>
          {choice && (
            <ul className="pane mb-4 divide-y divide-border overflow-hidden">
              {targets.map((t, i) => {
                const blocked = read[i].data?.blocker
                const why = blocked ?? note(t)
                return (
                  <li key={t.id} className="flex items-center gap-4 px-5 py-3.5">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-body font-medium">{t.name}</p>
                      {why && <p className="mt-0.5 text-caption text-pretty text-fg-muted">{why}</p>}
                    </div>
                    <Switch checked={going.some((g) => g.id === t.id)} disabled={!!blocked} onChange={(on) => setPicked({ ...picked, [t.id]: on })} label={t.name} />
                  </li>
                )
              })}
            </ul>
          )}
          {!choice && note(targets[0]) && <p className="mb-4 text-body text-fg-muted">{note(targets[0])}</p>}
          {needsToken && (
            <div className="mb-6">
              <TokenField {...SOURCES[p.source].field} value={token} onChange={setToken} note={keyNote(p.source)} />
            </div>
          )}
          {steps.length > 0 && (
            <ol className="pane divide-y divide-border overflow-hidden">
              {steps.map((s, i) => (
                <StepRow key={s.id} n={i + 1} step={s} skipped={(s.id === 'pause' && !pause) || (s.id === 'copy' && !copy)} onToggle={toggles[s.id]} />
              ))}
            </ol>
          )}
        </>
      )}
      {start.error && (
        <p ref={alert} role="alert" className="scroll-mb-32 mt-4 text-body text-danger">
          {refused && `${refused}: `}
          {errorMessage(start.error)}
        </p>
      )}
      <DialogFooter aside={steps.length > 0 && !blocker && source && <p className="text-caption text-fg-muted">If it fails, {SOURCES[source].name} goes on as before</p>}>
        <DialogCancel onClick={onCancel} />
        <Button type="submit" variant="primary" loading={start.isPending} disabled={going.length === 0 || !!wrong || pending}>
          {leads ? 'Switch' : pause ? 'Pause and Copy' : 'Copy'}
        </Button>
      </DialogFooter>
    </Form>
  )
}

const note = (t: Target) => (t.unwell?.length ? `${names(t.unwell)} ${t.unwell.length > 1 ? 'are' : 'is'} not online here` : undefined)

function StepRow({ n, step, skipped, onToggle }: { n: number; step: SwitchStep; skipped: boolean; onToggle?: (on: boolean) => void }) {
  return (
    <li className="px-5 py-3.5">
      <div className="flex min-h-6 items-center gap-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-4">
          <span className={cn('w-2.5 shrink-0 text-body text-fg-subtle tabular-nums transition-opacity duration-surface', skipped && 'opacity-50')}>{n}</span>
          <div className="min-w-0">
            <p className={cn('text-body font-medium transition-opacity duration-surface', skipped && 'opacity-50')}>{step.title}</p>
            {step.note && <p className="mt-0.5 text-caption text-pretty text-fg-muted">{step.note}</p>}
          </div>
        </div>
        {onToggle && <Switch checked={!skipped} onChange={onToggle} label={step.title} />}
      </div>
      {step.domains && (
        <ul className="mt-2.5 flex flex-col gap-3 pl-[26px]">
          {step.domains.map((d) => (
            <li key={d.domainId} className="text-caption">
              <p className="text-body break-words">{d.hostname}</p>
              {d.mode === 'cloudflare' ? <Changes d={d} /> : <Records d={d} />}
            </li>
          ))}
        </ul>
      )}
      {step.id === 'hand' && <CouldBeOurs domains={step.domains ?? []} />}
    </li>
  )
}

type PlannedDomain = CutoverPlan['domains'][number]

/** What changes in Cloudflare: the record there now, and the one that takes its place. */
function Changes({ d }: { d: PlannedDomain }) {
  const changes = d.plan?.changes?.filter((c) => c.action !== 'keep') ?? []
  return changes.map((c, i) => (
    <p key={i} className="mt-0.5 flex flex-wrap items-center gap-x-2 text-fg-muted">
      {c.before && <RecordOf r={c.before} />}
      {c.before && c.after && <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-label="becomes" />}
      {c.after && <RecordOf r={c.after} />}
      {!c.after ? 'removed' : !c.before && 'added'}
    </p>
  ))
}

const RecordOf = ({ r }: { r: CloudflareRecord }) => (
  <span className="min-w-0 break-all">
    {r.type} {r.content}
  </span>
)

/** What to enter where the domain's DNS is. */
function Records({ d }: { d: PlannedDomain }) {
  return (d.records ?? []).map((r) => (
    <p key={r.type + r.value} className="flex min-h-8 flex-wrap items-center gap-x-2 text-fg-muted">
      <span>{r.type}</span>
      <span className="break-all">{r.name}</span>
      <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-label="to" />
      <span className="flex min-w-0 items-center gap-1">
        <span className="min-w-0 break-all text-fg">{r.value}</span>
        {!r.value.includes(' ') && <CopyButton value={r.value} label={`Copy ${r.value}`} />}
      </span>
    </p>
  ))
}

/** Domains whose DNS is on Cloudflare could be changed by Servera, if it were connected. */
function CouldBeOurs({ domains }: { domains: PlannedDomain[] }) {
  const notes = [...new Set(domains.flatMap((d) => (d.note ? [d.note] : [])))]
  const cloudflare = useQuery({ ...cloudflareQuery, enabled: notes.length > 0, staleTime: 60_000 })
  if (notes.length === 0) return null
  if (cloudflare.data?.connected === false) {
    return (
      <p className="mt-2.5 pl-[26px] text-caption text-fg-muted">
        <Link to="/settings/$pane" params={{ pane: 'domains' }} className="font-medium text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg">
          Connect Cloudflare
        </Link>{' '}
        and Servera changes the records that are there
      </p>
    )
  }
  return notes.map((n) => (
    <p key={n} className="mt-2.5 pl-[26px] text-caption text-pretty text-warning">
      {n}
    </p>
  ))
}
