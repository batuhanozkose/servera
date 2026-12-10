import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Eye, Filter, Plus, RefreshCw, Search, Table2, Trash2, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { bytes } from '@/lib/format'
import type { DBColumn, DBFilter, DBRowChange, DBRowsPage, DBTable } from '@/lib/types'
import { Cell, DataGrid } from './DataGrid'
import { compact, count, prettyJSON } from './format'

const PAGE = 50

const OPS: Array<{ op: DBFilter['op']; label: string; value: boolean }> = [
  { op: 'contains', label: 'contains', value: true },
  { op: 'eq', label: 'is', value: true },
  { op: 'neq', label: 'is not', value: true },
  { op: 'gt', label: 'greater than', value: true },
  { op: 'lt', label: 'less than', value: true },
  { op: 'null', label: 'is NULL', value: false },
  { op: 'notnull', label: 'is not NULL', value: false },
]

/** Postgres, MySQL and MariaDB: the tables on the left, the chosen one's rows on the right. */
export function PgData({ serviceId, envId, canEdit }: { serviceId: string; envId: string; canEdit: boolean }) {
  const tables = useQuery({
    queryKey: ['service', serviceId, envId, 'db', 'tables'],
    queryFn: () => api.dbTables(serviceId, envId),
  })
  const [chosen, setChosen] = useState<string>()
  const list = tables.data ?? []
  const table = chosen ?? (list[0] ? `${list[0].schema}.${list[0].name}` : undefined)

  if (tables.isError) return <ErrorState message={errorMessage(tables.error)} onRetry={() => void tables.refetch()} />
  if (tables.isPending) return <SkeletonRows rows={8} />
  if (list.length === 0) {
    return (
      <EmptyState
        icon={<Table2 />}
        title="No tables yet"
        description="Tables your app creates show here. Create one from Query, or let the app's migrations run."
      />
    )
  }
  return (
    <div className="flex min-h-0 flex-1 gap-4">
      <TableList tables={list} value={table} onChange={setChosen} onRefresh={() => void tables.refetch()} refreshing={tables.isFetching} />
      {table && <Rows key={table} serviceId={serviceId} envId={envId} table={table} canEdit={canEdit} meta={list.find((t) => `${t.schema}.${t.name}` === table)} />}
    </div>
  )
}

/** The tables (or collections) of a database, grouped by schema (or database), searched as you type. */
export function TableList({
  tables,
  value,
  onChange,
  onRefresh,
  refreshing,
  noun = 'tables',
}: {
  tables: DBTable[]
  value?: string
  onChange: (t: string) => void
  onRefresh: () => void
  refreshing: boolean
  noun?: 'tables' | 'collections'
}) {
  const [q, setQ] = useState('')
  const shown = tables.filter((t) => `${t.schema}.${t.name}`.toLowerCase().includes(q.toLowerCase()))
  const schemas = [...new Set(shown.map((t) => t.schema))]
  return (
    <nav aria-label={noun === 'tables' ? 'Tables' : 'Collections'} className="flex w-56 shrink-0 flex-col">
      <div className="mb-2 flex items-center gap-1.5">
        <label className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={`Find in ${tables.length} ${noun}`}
            aria-label={noun === 'tables' ? 'Find a table' : 'Find a collection'}
            className="h-8 w-full rounded-[9px] bg-surface-2 pr-2 pl-8 text-[12.5px] outline-none placeholder:text-fg-subtle focus:ring-2 focus:ring-accent/40"
          />
        </label>
        <IconButton size="sm" label={`Reload ${noun}`} onClick={onRefresh}>
          <RefreshCw className={cn('size-3.5', refreshing && 'animate-spin')} />
        </IconButton>
      </div>
      <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
        {schemas.map((schema) => (
          <div key={schema} className="mb-2">
            {schemas.length > 1 && <p className="px-2 pt-1 pb-1 text-[11px] font-semibold tracking-wide text-fg-subtle uppercase">{schema}</p>}
            {shown
              .filter((t) => t.schema === schema)
              .map((t) => {
                const id = `${t.schema}.${t.name}`
                return (
                  <button
                    key={id}
                    type="button"
                    onClick={() => onChange(id)}
                    aria-current={value === id ? 'true' : undefined}
                    className={cn(
                      'flex w-full items-center gap-2 rounded-[8px] px-2 py-1.5 text-left text-[13px] transition-colors',
                      value === id ? 'bg-surface-3 font-medium text-fg' : 'text-fg-muted hover:bg-surface-2 hover:text-fg',
                    )}
                  >
                    {t.kind === 'table' || t.kind === 'partitioned' ? (
                      <Table2 className="size-3.5 shrink-0 opacity-60" aria-hidden />
                    ) : (
                      <Eye className="size-3.5 shrink-0 opacity-60" aria-label={t.kind} />
                    )}
                    <span className="min-w-0 flex-1 truncate">{t.name}</span>
                    <span className="shrink-0 text-[11.5px] text-fg-subtle tabular-nums" title={`${bytes(t.bytes)}`}>
                      {t.estimate >= 0 ? compact(t.estimate) : ''}
                    </span>
                  </button>
                )
              })}
          </div>
        ))}
        {shown.length === 0 && <p className="px-2 text-[12.5px] text-fg-muted">No {noun === 'tables' ? 'table' : 'collection'} matches.</p>}
      </div>
    </nav>
  )
}

function keyOf(cols: DBColumn[], row: Array<string | null>): Record<string, string> | null {
  const key: Record<string, string> = {}
  for (const [i, c] of cols.entries()) {
    if (!c.pk) continue
    const v = row[i]
    if (v == null) return null
    key[c.name] = v
  }
  return Object.keys(key).length ? key : null
}

function Rows({ serviceId, envId, table, canEdit, meta }: { serviceId: string; envId: string; table: string; canEdit: boolean; meta?: DBTable }) {
  const qc = useQueryClient()
  const [offset, setOffset] = useState(0)
  const [sort, setSort] = useState<{ column: string; desc: boolean }>()
  const [filters, setFilters] = useState<DBFilter[]>([])
  const [open, setOpen] = useState<number | 'new'>()
  // Staged edits, by row index on this page (updates and deletes) and new rows.
  const [staged, setStaged] = useState<Record<number, DBRowChange>>({})
  const [inserts, setInserts] = useState<Array<Record<string, string | null>>>([])
  const key = ['service', serviceId, envId, 'db', 'rows', table, offset, sort, filters] as const
  const page = useQuery({
    queryKey: key,
    queryFn: () => api.dbRows(serviceId, envId, { table, offset, limit: PAGE, sort: sort?.column, desc: sort?.desc, filters }),
    placeholderData: keepPreviousData,
  })
  const p = page.data
  const editable = canEdit && meta?.kind === 'table' && !!meta?.hasPk
  const pending = Object.keys(staged).length + inserts.length

  const apply = useMutation({
    mutationFn: () => {
      const changes: DBRowChange[] = [...Object.values(staged), ...inserts.map((values) => ({ op: 'insert' as const, values }))]
      return api.dbApplyRows(serviceId, envId, table, changes)
    },
    meta: { silent: true },
    onSuccess: (r) => {
      toast.success(`${r.applied} ${r.applied === 1 ? 'change' : 'changes'} saved to ${table}`)
      setStaged({})
      setInserts([])
      setOpen(undefined)
      void qc.invalidateQueries({ queryKey: ['service', serviceId, envId, 'db'] })
    },
    onError: (e) => toast.error(errorMessage(e)),
  })

  const go = (o: number) => {
    if (pending > 0 && !confirm('Discard the changes you have not applied?')) return
    setStaged({})
    setInserts([])
    setOpen(undefined)
    setOffset(Math.max(0, o))
  }

  return (
    <div className="relative flex min-w-0 flex-1 flex-col gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="min-w-0 truncate text-[15px] font-semibold tracking-tight">{meta && meta.schema !== 'public' && <span className="font-normal text-fg-subtle">{meta.schema}.</span>}
          {meta ? meta.name : table}
        </h3>
        {p && (
          <span className="text-[12.5px] text-fg-muted tabular-nums">
            {p.exact ? '' : '~'}
            {count(Math.max(p.total, 0))} {p.total === 1 ? 'row' : 'rows'}
          </span>
        )}
        <div className="ml-auto flex items-center gap-1.5">
          <FilterButton columns={p?.columns ?? []} onAdd={(f) => { setFilters((x) => [...x, f]); go(0) }} />
          {editable && (
            <Button size="sm" variant="outline" icon={<Plus className="size-3.5" />} onClick={() => setOpen('new')}>
              Row
            </Button>
          )}
          <IconButton size="sm" label="Reload rows" onClick={() => void page.refetch()}>
            <RefreshCw className={cn('size-3.5', page.isFetching && 'animate-spin')} />
          </IconButton>
        </div>
      </div>
      {filters.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {filters.map((f, i) => (
            <span key={i} className="inline-flex h-7 items-center gap-1.5 rounded-[8px] bg-surface-2 pr-1 pl-2.5 text-[12.5px]">
              <span className="font-medium">{f.c}</span>
              <span className="text-fg-muted">{OPS.find((o) => o.op === f.op)?.label}</span>
              {f.v !== undefined && OPS.find((o) => o.op === f.op)?.value && <span className="font-mono">{f.v}</span>}
              <button
                type="button"
                aria-label="Remove filter"
                onClick={() => {
                  setFilters((x) => x.filter((_, j) => j !== i))
                  go(0)
                }}
                className="inline-flex size-5 items-center justify-center rounded-[6px] text-fg-muted hover:bg-surface-3 hover:text-fg"
              >
                <X className="size-3" />
              </button>
            </span>
          ))}
        </div>
      )}
      {pending > 0 && (
        <div className="flex items-center gap-2 rounded-[12px] bg-[color-mix(in_srgb,var(--change)_8%,var(--surface))] py-1.5 pr-1.5 pl-3.5 shadow-[0_0_0_1px_color-mix(in_srgb,var(--change)_45%,transparent)]">
          <p className="flex-1 text-[13px] font-semibold text-change">
            {pending} {pending === 1 ? 'change' : 'changes'} to apply
          </p>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              setStaged({})
              setInserts([])
            }}
          >
            Discard
          </Button>
          <button
            type="button"
            onClick={() => apply.mutate()}
            disabled={apply.isPending}
            className="inline-flex h-7 items-center rounded-[9px] bg-change px-3 text-[13px] font-semibold text-white hover:opacity-90 disabled:opacity-60"
          >
            {apply.isPending ? 'Applying…' : 'Apply'}
          </button>
        </div>
      )}
      {page.isError ? (
        <ErrorState message={errorMessage(page.error)} onRetry={() => void page.refetch()} />
      ) : !p ? (
        <SkeletonRows rows={10} />
      ) : p.rows.length === 0 ? (
        <p className="rounded-[14px] bg-surface-2/40 px-4 py-10 text-center text-[13px] text-fg-muted">
          {filters.length ? 'No row matches the filters.' : 'This table is empty.'}
        </p>
      ) : (
        <DataGrid
          className="min-h-0"
          columns={p.columns}
          rows={shownRows(p, staged)}
          changed={changedCells(p, staged)}
          cut={p.cut}
          selected={typeof open === 'number' ? open : undefined}
          onRow={setOpen}
          sort={sort}
          onSort={(c) => {
            setSort((s) => (s?.column === c ? (s.desc ? undefined : { column: c, desc: true }) : { column: c, desc: false }))
            go(0)
          }}
          marks={Object.fromEntries(Object.entries(staged).map(([i, c]) => [i, c.op === 'delete' ? 'delete' : 'update']))}
        />
      )}
      {p && p.rows.length > 0 && (
        <div className="flex items-center justify-between text-[12.5px] text-fg-muted">
          <span className="tabular-nums">
            {count(offset + 1)}–{count(offset + p.rows.length)}
            {p.total >= 0 && ` of ${p.exact ? '' : '~'}${count(p.total)}`}
          </span>
          <div className="flex items-center gap-1">
            <IconButton size="sm" label="Previous page" disabled={offset === 0} onClick={() => go(offset - PAGE)}>
              <ChevronLeft className="size-4" />
            </IconButton>
            <IconButton size="sm" label="Next page" disabled={p.rows.length < PAGE} onClick={() => go(offset + PAGE)}>
              <ChevronRight className="size-4" />
            </IconButton>
          </div>
        </div>
      )}
      {open !== undefined && p && (
        <RowSheet
          key={String(open)}
          serviceId={serviceId}
          envId={envId}
          table={table}
          page={p}
          index={open}
          editable={editable}
          staged={typeof open === 'number' ? staged[open] : undefined}
          onClose={() => setOpen(undefined)}
          onStage={(ch) => {
            if (open === 'new') {
              if (ch) setInserts((x) => [...x, ch.values ?? {}])
            } else {
              setStaged((x) => {
                const next = { ...x }
                if (ch) next[open] = ch
                else delete next[open]
                return next
              })
            }
            setOpen(undefined)
          }}
        />
      )}
    </div>
  )
}

/** The page with staged values in place, so the grid shows what Apply will write. */
function shownRows(p: DBRowsPage, staged: Record<number, DBRowChange>) {
  return p.rows.map((row, i) => {
    const ch = staged[i]
    if (ch?.op !== 'update' || !ch.values) return row
    return row.map((v, j) => (p.columns[j].name in ch.values! ? ch.values![p.columns[j].name] : v))
  })
}

function changedCells(p: DBRowsPage, staged: Record<number, DBRowChange>) {
  const out = new Set<string>()
  for (const [i, ch] of Object.entries(staged)) {
    if (ch.op !== 'update' || !ch.values) continue
    p.columns.forEach((c, j) => {
      if (c.name in ch.values!) out.add(`${i}:${j}`)
    })
  }
  return out
}

function FilterButton({ columns, onAdd }: { columns: DBColumn[]; onAdd: (f: DBFilter) => void }) {
  const [openPop, setOpenPop] = useState(false)
  const [c, setC] = useState('')
  const [op, setOp] = useState<DBFilter['op']>('contains')
  const [v, setV] = useState('')
  const column = c || columns[0]?.name || ''
  const needsValue = OPS.find((o) => o.op === op)?.value
  return (
    <PopoverRoot open={openPop} onOpenChange={setOpenPop}>
      <PopoverTrigger asChild>
        <Button size="sm" variant="outline" icon={<Filter className="size-3.5" />} disabled={columns.length === 0}>
          Filter
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 p-3">
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            onAdd({ c: column, op, v: needsValue ? v : undefined })
            setV('')
            setOpenPop(false)
          }}
        >
          <select value={column} onChange={(e) => setC(e.target.value)} aria-label="Column" className="h-8 rounded-[8px] bg-surface-2 px-2 text-[13px]">
            {columns.map((x) => (
              <option key={x.name} value={x.name}>
                {x.name}
              </option>
            ))}
          </select>
          <select value={op} onChange={(e) => setOp(e.target.value as DBFilter['op'])} aria-label="Condition" className="h-8 rounded-[8px] bg-surface-2 px-2 text-[13px]">
            {OPS.map((o) => (
              <option key={o.op} value={o.op}>
                {o.label}
              </option>
            ))}
          </select>
          {needsValue && (
            <input
              autoFocus
              value={v}
              onChange={(e) => setV(e.target.value)}
              placeholder="Value"
              aria-label="Value"
              className="h-8 rounded-[8px] bg-surface-2 px-2.5 font-mono text-[12.5px] outline-none focus:ring-2 focus:ring-accent/40"
            />
          )}
          <Button size="sm" variant="primary" type="submit">
            Add Filter
          </Button>
        </form>
      </PopoverContent>
    </PopoverRoot>
  )
}

/**
 * A row, every field in full: its value (JSON indented), and for an editable table, fields to
 * change it. Changes are staged, not saved: the grid shows them until Apply.
 */
function RowSheet({
  serviceId,
  envId,
  table,
  page,
  index,
  editable,
  staged,
  onClose,
  onStage,
}: {
  serviceId: string
  envId: string
  table: string
  page: DBRowsPage
  index: number | 'new'
  editable: boolean
  staged?: DBRowChange
  onClose: () => void
  onStage: (ch: DBRowChange | null) => void
}) {
  const cols = page.columns
  const row = index === 'new' ? null : page.rows[index]
  const key = row ? keyOf(cols, row) : null
  const hasCut = index !== 'new' && page.cut.some(([r]) => r === index)
  // A shortened value is read in full before it can be shown or changed.
  const full = useQuery({
    queryKey: ['service', serviceId, envId, 'db', 'row', table, key],
    queryFn: () =>
      api.dbRows(serviceId, envId, {
        table,
        limit: 1,
        full: true,
        filters: Object.entries(key ?? {}).map(([c, v]) => ({ c, op: 'eq' as const, v })),
      }),
    enabled: hasCut && !!key,
  })
  const values = useMemo(() => (hasCut && full.data?.rows[0] ? full.data.rows[0] : row), [hasCut, full.data, row])
  const [draft, setDraft] = useState<Record<string, string | null>>(() => ({ ...(staged?.values ?? {}) }))
  const changed = Object.keys(draft).length > 0
  const isNew = index === 'new'
  // Reading first; Edit turns the values into fields (a new row starts there).
  const [editing, setEditing] = useState(isNew || !!staged?.values)

  return (
    <aside
      aria-label="Row"
      className="absolute inset-y-0 right-0 z-20 flex w-[min(420px,100%)] flex-col overflow-hidden rounded-[16px] bg-surface shadow-[0_20px_60px_-20px_rgb(0_0_0/0.5),0_0_0_0.5px_var(--border-strong)] animate-slide-in"
    >
      <header className="flex items-center gap-2 border-b border-border px-4 py-3">
        <h4 className="min-w-0 flex-1 truncate text-[14px] font-semibold">
          {isNew ? 'New row' : key ? Object.entries(key).map(([k, v]) => `${k} ${v}`).join(' · ') : `Row ${index + 1}`}
        </h4>
        <IconButton size="sm" label="Close" onClick={onClose}>
          <X className="size-4" />
        </IconButton>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
        {hasCut && full.isPending ? (
          <SkeletonRows rows={6} />
        ) : (
          <dl className="flex flex-col gap-3.5">
            {hasCut && !key && (
              <p className="rounded-[9px] bg-surface-2 px-3 py-2 text-[12px] text-fg-muted">
                Long values are shortened to 2,000 characters here; without a primary key the row cannot be read again in full. Use Query for the whole value.
              </p>
            )}
            {cols.map((c, i) => {
              const original = values?.[i] ?? null
              const edited = c.name in draft
              const value = edited ? draft[c.name] : isNew ? null : original
              const json = value ? prettyJSON(value) : null
              const canChange = editing && (editable || isNew) && !c.generated
              return (
                <div key={c.name}>
                  <dt className="mb-1 flex items-baseline gap-2">
                    <span className="text-[12.5px] font-semibold">{c.name}</span>
                    <span className="text-[11px] text-fg-subtle">{c.type}</span>
                    {c.pk && <span className="text-[11px] text-fg-subtle">primary key</span>}
                    {edited && <span className="ml-auto text-[11px] font-medium text-change">changed</span>}
                    {!edited && value != null && <span className="ml-auto"><CopyButton value={value} /></span>}
                  </dt>
                  <dd>
                    {canChange ? (
                      <div className="flex flex-col gap-1">
                        <textarea
                          aria-label={c.name}
                          value={value ?? ''}
                          placeholder={
                            value !== null ? '' : isNew && c.default ? `default: ${c.default}` : isNew && !c.nullable ? 'Required' : 'NULL'
                          }
                          rows={Math.min(8, Math.max(1, (json ?? value ?? '').split('\n').length, Math.ceil((value ?? '').length / 52)))}
                          onChange={(e) => setDraft((d) => ({ ...d, [c.name]: e.target.value }))}
                          className={cn(
                            'w-full resize-y rounded-[9px] bg-surface-2 px-2.5 py-1.5 font-mono text-[12.5px] outline-none focus:ring-2 focus:ring-accent/40',
                            edited && 'shadow-[inset_0_0_0_1px_var(--change)]',
                          )}
                        />
                        {c.nullable && (
                          <button
                            type="button"
                            onClick={() => setDraft((d) => ({ ...d, [c.name]: null }))}
                            className="self-start text-[11.5px] text-fg-muted hover:text-fg"
                          >
                            Set NULL
                          </button>
                        )}
                      </div>
                    ) : json ? (
                      <pre className="max-h-72 overflow-auto rounded-[9px] bg-surface-2 px-2.5 py-2 font-mono text-[12px] leading-relaxed">{json}</pre>
                    ) : (
                      <p className="font-mono text-[12.5px] break-words whitespace-pre-wrap">
                        <Cell value={value} />
                      </p>
                    )}
                  </dd>
                </div>
              )
            })}
          </dl>
        )}
      </div>
      {(editable || isNew) && (
        <footer className="flex items-center gap-2 border-t border-border px-4 py-3">
          {!isNew && key && (
            <Button
              size="sm"
              variant="destructive"
              icon={<Trash2 className="size-3.5" />}
              onClick={() => onStage(staged?.op === 'delete' ? null : { op: 'delete', key })}
            >
              {staged?.op === 'delete' ? 'Keep Row' : 'Delete Row'}
            </Button>
          )}
          <div className="ml-auto flex gap-1.5">
            {staged && (
              <Button size="sm" variant="ghost" onClick={() => onStage(null)}>
                Undo
              </Button>
            )}
            {!editing ? (
              <Button size="sm" variant="secondary" onClick={() => setEditing(true)}>
                Edit
              </Button>
            ) : (
              <Button
                size="sm"
                variant="secondary"
                disabled={!changed && !isNew}
                onClick={() => onStage(isNew ? { op: 'insert', values: draft } : key ? { op: 'update', key, values: draft } : null)}
              >
                {isNew ? 'Stage New Row' : 'Stage Changes'}
              </Button>
            )}
          </div>
        </footer>
      )}
    </aside>
  )
}
