import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Check, Clock, Columns2, Ellipsis, Pencil, Plus, SquarePlus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'
import { projectObservabilityRoute } from '@/app/router'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useCanvas, useProject } from '@/lib/queries'
import type { DashboardBlock } from '@/lib/types'
import { BlockDialog } from './BlockDialog'
import { BlockBody } from './blocks'
import { type BlockContext, RANGES, type RangeId, simpleDashboard } from './catalog'

/**
 * Observability (experience.md, "Observability"): the environment's own dashboard of blocks —
 * usage, resource charts, HTTP traffic and logs across its services — on one time range,
 * refreshing on its own while Live is on.
 */
export function ObservabilityPage() {
  const { projectId } = projectObservabilityRoute.useParams()
  const search = projectObservabilityRoute.useSearch()
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env =
    environments.find((e) => e.id === search.env) ?? environments.find((e) => e.slug === 'production') ?? environments[0]
  const canvas = useCanvas(projectId, env?.id)
  const services = useMemo(() => canvas.data?.services ?? [], [canvas.data])
  const [range, setRange] = useState<RangeId>('1h')
  const [live, setLive] = useState(true)
  const [editing, setEditing] = useState<DashboardBlock | 'new' | null>(null)
  const qc = useQueryClient()

  const dashboardKey = ['dashboard', projectId, env?.id]
  const dashboard = useQuery({
    queryKey: dashboardKey,
    queryFn: () => api.dashboard(projectId, env!.id),
    enabled: !!env,
  })
  const save = useMutation({
    mutationFn: (blocks: DashboardBlock[]) => api.saveDashboard(projectId, env!.id, blocks),
    onMutate: async (blocks) => {
      await qc.cancelQueries({ queryKey: dashboardKey })
      const prev = qc.getQueryData(dashboardKey)
      qc.setQueryData(dashboardKey, { blocks })
      return { prev }
    },
    onError: (e, _b, c) => {
      qc.setQueryData(dashboardKey, c?.prev)
      toast.error(errorMessage(e))
    },
  })

  // Colour follows the service: its place in the project, whatever the block shows.
  const slotOf = useMemo(() => {
    const order = new Map<string, number>()
    services.forEach((s, i) => {
      order.set(s.service.id, i)
      s.volumes.forEach((v) => order.set(v.id, i))
    })
    return (id: string) => order.get(id) ?? 0
  }, [services])

  if (project.isError) return <ErrorState message={errorMessage(project.error)} />
  if (!env) return null
  const ctx: BlockContext = { projectId, envId: env.id, range, live, slotOf }
  const blocks = dashboard.data?.blocks ?? []
  const setBlocks = (next: DashboardBlock[]) => save.mutate(next)
  const move = (i: number, d: -1 | 1) => {
    const next = [...blocks]
    const [b] = next.splice(i, 1)
    next.splice(i + d, 0, b)
    setBlocks(next)
  }

  return (
    <div className="h-full overflow-y-auto">
      <div className="flex flex-col gap-5 p-5">
        <div className="flex items-center justify-between gap-3">
          <Button icon={<SquarePlus className="size-4" />} onClick={() => setEditing('new')} disabled={!dashboard.data}>
            Add Block
          </Button>
          <div className="flex items-center gap-2">
            <MenuRoot>
              <MenuTrigger className="inline-flex h-9 items-center gap-2 rounded-[11px] px-3 text-[13.5px] font-medium shadow-[inset_0_0_0_1px_var(--border-strong)] transition-colors hover:bg-surface-2">
                <Clock className="size-4 text-fg-muted" />
                {RANGES.find((r) => r.id === range)?.label}
              </MenuTrigger>
              <MenuContent align="end">
                {RANGES.map((r) => (
                  <MenuItem key={r.id} onSelect={() => setRange(r.id)}>
                    <span className="flex-1">{r.label}</span>
                    {r.id === range && <Check className="size-3.5" />}
                  </MenuItem>
                ))}
              </MenuContent>
            </MenuRoot>
            <Tooltip content={live ? 'Live: refreshing every 15 seconds. Click to pause.' : 'Paused. Click to refresh live.'} side="bottom">
              <button
                type="button"
                aria-pressed={live}
                aria-label={live ? 'Pause live updates' : 'Resume live updates'}
                onClick={() => setLive((l) => !l)}
                className={cn(
                  'inline-flex h-9 items-center gap-2 rounded-[11px] px-3 text-[13.5px] font-medium transition-colors',
                  live ? 'bg-success-soft text-success' : 'text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2',
                )}
              >
                <span className="relative inline-flex size-2">
                  {live && <span className="absolute inset-0 rounded-full bg-success animate-pulse-dot" />}
                  <span className={cn('relative size-2 rounded-full', live ? 'bg-success' : 'bg-fg-subtle')} />
                </span>
                {live ? 'Live' : 'Paused'}
              </button>
            </Tooltip>
          </div>
        </div>

        {dashboard.isPending ? (
          <div className="grid grid-cols-2 gap-5">
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className="h-[320px] animate-pulse rounded-[18px] bg-surface/60" />
            ))}
          </div>
        ) : dashboard.isError ? (
          <ErrorState message={errorMessage(dashboard.error)} onRetry={() => void dashboard.refetch()} />
        ) : blocks.length === 0 ? (
          <EmptyDashboard
            onAdd={() => setEditing('new')}
            onSimple={() => {
              setBlocks(simpleDashboard())
              toast.success('Dashboard created')
            }}
          />
        ) : (
          <div className="grid grid-cols-1 gap-5 xl:grid-cols-2">
            {blocks.map((b, i) => (
              <section
                key={b.id}
                className={cn('flex min-w-0 flex-col rounded-[18px] border border-border bg-surface p-5', b.wide && 'xl:col-span-2')}
              >
                <header className="mb-4 flex items-start gap-3">
                  <div className="min-w-0 flex-1">
                    <h2 className="truncate text-[15px] font-semibold">{b.title}</h2>
                    {b.description && <p className="mt-0.5 text-[12.5px] text-fg-muted">{b.description}</p>}
                  </div>
                  <MenuRoot>
                    <MenuTrigger
                      aria-label={`${b.title} options`}
                      className="-mt-1 -mr-1 inline-flex size-8 items-center justify-center rounded-[9px] text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg"
                    >
                      <Ellipsis className="size-4" />
                    </MenuTrigger>
                    <MenuContent align="end">
                      <MenuItem icon={<Pencil />} onSelect={() => setEditing(b)}>
                        Edit…
                      </MenuItem>
                      <MenuItem
                        icon={<Columns2 />}
                        onSelect={() => setBlocks(blocks.map((x) => (x.id === b.id ? { ...x, wide: !x.wide } : x)))}
                      >
                        {b.wide ? 'Half Width' : 'Full Width'}
                      </MenuItem>
                      <MenuItem icon={<ArrowUp />} disabled={i === 0} onSelect={() => move(i, -1)}>
                        Move Up
                      </MenuItem>
                      <MenuItem icon={<ArrowDown />} disabled={i === blocks.length - 1} onSelect={() => move(i, 1)}>
                        Move Down
                      </MenuItem>
                      <MenuSeparator />
                      <MenuItem icon={<Trash2 />} danger onSelect={() => setBlocks(blocks.filter((x) => x.id !== b.id))}>
                        Remove
                      </MenuItem>
                    </MenuContent>
                  </MenuRoot>
                </header>
                <BlockBody block={b} ctx={ctx} />
              </section>
            ))}
          </div>
        )}
      </div>

      <BlockDialog
        open={editing !== null}
        onOpenChange={(o) => !o && setEditing(null)}
        initial={editing && editing !== 'new' ? editing : undefined}
        services={services}
        ctx={ctx}
        onSave={(b) => {
          setBlocks(editing === 'new' ? [...blocks, b] : blocks.map((x) => (x.id === b.id ? b : x)))
          setEditing(null)
        }}
      />
    </div>
  )
}

function EmptyDashboard({ onAdd, onSimple }: { onAdd: () => void; onSimple: () => void }) {
  return (
    <div className="flex min-h-[520px] flex-col items-center justify-center rounded-[18px] border border-dashed border-border-strong px-6 py-16 text-center">
      <div aria-hidden className="grid grid-cols-2 gap-1.5">
        {[0.5, 0.8, 0.35, 0.65].map((h, i) => (
          <div key={i} className="flex h-[72px] w-[104px] flex-col gap-2 rounded-[10px] border border-border-strong bg-surface p-2">
            <span className="h-1.5 w-8 rounded-full bg-surface-3" />
            <div className="flex flex-1 items-end gap-[3px]">
              {Array.from({ length: 12 }, (_, j) => (
                <span
                  key={j}
                  className="flex-1 rounded-[1px] bg-fg-subtle/40"
                  style={{ height: `${20 + Math.abs(Math.sin((j + 1) * (i + 2))) * 80 * h}%` }}
                />
              ))}
            </div>
          </div>
        ))}
      </div>
      <h2 className="mt-7 text-[19px] font-semibold">Observe this environment</h2>
      <p className="mt-2 max-w-sm text-[14px] leading-relaxed text-fg-muted">
        Usage, resource charts, HTTP traffic and logs of every service here, on one page you arrange yourself.
      </p>
      <div className="mt-7 flex w-full max-w-xs flex-col gap-2.5">
        <Button variant="primary" onClick={onSimple}>
          Start with a Simple Dashboard
        </Button>
        <Button icon={<Plus className="size-4" />} onClick={onAdd}>
          Add a Block
        </Button>
      </div>
    </div>
  )
}
