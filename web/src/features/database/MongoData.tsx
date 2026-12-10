import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, ChevronsDownUp, ChevronsUpDown, FileJson, Pencil, Plus, Search, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { EmptyState, ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { DBTable, MongoDocument } from '@/lib/types'
import { count } from './format'
import { TableList } from './PgData'
import { JsonTree } from './JsonTree'
import { shellText } from './shell'

const PAGE = 20

/** MongoDB: the collections on the left, the chosen one's documents on the right. */
export function MongoData({ serviceId, envId, canEdit }: { serviceId: string; envId: string; canEdit: boolean }) {
  const tables = useQuery({
    queryKey: ['service', serviceId, envId, 'db', 'tables'],
    queryFn: () => api.dbTables(serviceId, envId),
  })
  const [chosen, setChosenState] = useState<string>()
  // Query runs on the database being browsed.
  const setChosen = (t: string) => {
    setChosenState(t)
    localStorage.setItem(`servera.query-db.${serviceId}.${envId}`, t.split('.')[0])
  }
  const list = tables.data ?? []
  const table = chosen ?? (list[0] ? `${list[0].schema}.${list[0].name}` : undefined)

  if (tables.isError) return <ErrorState message={errorMessage(tables.error)} onRetry={() => void tables.refetch()} />
  if (tables.isPending) return <SkeletonRows rows={8} />
  if (list.length === 0) {
    return (
      <EmptyState
        icon={<FileJson />}
        title="No collections yet"
        description="Collections show here once the app writes its first document. MongoDB creates a database and a collection on the first insert."
      />
    )
  }
  return (
    <div className="flex min-h-0 flex-1 gap-4">
      <TableList noun="collections" tables={list} value={table} onChange={setChosen} onRefresh={() => void tables.refetch()} refreshing={tables.isFetching} />
      {table && (
        <Documents key={table} serviceId={serviceId} envId={envId} table={table} canEdit={canEdit} meta={list.find((t) => `${t.schema}.${t.name}` === table)} />
      )}
    </div>
  )
}

function Documents({ serviceId, envId, table, canEdit, meta }: { serviceId: string; envId: string; table: string; canEdit: boolean; meta?: DBTable }) {
  const qc = useQueryClient()
  const [skip, setSkip] = useState(0)
  const [draft, setDraft] = useState('')
  const [filter, setFilter] = useState('')
  const [sortDraft, setSortDraft] = useState('')
  const [sort, setSort] = useState('')
  const [adding, setAdding] = useState(false)
  const key = ['service', serviceId, envId, 'db', 'documents', table, filter, sort, skip] as const
  const page = useQuery({
    queryKey: key,
    queryFn: () => api.dbDocuments(serviceId, envId, { table, filter: filter || undefined, sort: sort || undefined, skip, limit: PAGE }),
    placeholderData: keepPreviousData,
    meta: { silent: true },
  })
  const editable = canEdit && meta?.kind === 'table'
  const refresh = () => void qc.invalidateQueries({ queryKey: ['service', serviceId, envId, 'db'] })
  const p = page.data
  const total = p?.total ?? -1

  return (
    <div className="flex min-w-0 flex-1 flex-col gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="min-w-0 truncate text-[15px] font-semibold tracking-tight">
          <span className="font-normal text-fg-subtle">{meta?.schema}.</span>
          {meta?.name ?? table}
        </h3>
        {p && total >= 0 && (
          <span className="text-[12.5px] text-fg-muted tabular-nums">
            {p.exact ? '' : '~'}
            {count(total)} {total === 1 ? 'document' : 'documents'}
          </span>
        )}
        {meta?.kind === 'view' && <span className="text-[12.5px] text-fg-subtle">read-only view</span>}
        {editable && (
          <Button size="sm" variant="outline" className="ml-auto" icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            Document
          </Button>
        )}
      </div>

      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setSkip(0)
          setFilter(draft.trim())
          setSort(sortDraft.trim())
        }}
      >
        <label className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
          <input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            spellCheck={false}
            aria-label="Filter"
            placeholder='Filter, e.g. { status: "active", age: { $gt: 30 } }'
            className="h-9 w-full rounded-[10px] bg-surface-2 pr-3 pl-9 font-mono text-[12.5px] outline-none placeholder:font-sans placeholder:text-fg-subtle focus:ring-2 focus:ring-accent/40"
          />
        </label>
        <input
          value={sortDraft}
          onChange={(e) => setSortDraft(e.target.value)}
          spellCheck={false}
          aria-label="Sort"
          placeholder="Sort, e.g. { _id: -1 }"
          title="Newest first: { _id: -1 }"
          className="h-9 w-44 rounded-[10px] bg-surface-2 px-3 font-mono text-[12.5px] outline-none placeholder:font-sans placeholder:text-fg-subtle focus:ring-2 focus:ring-accent/40"
        />
        {(filter || sort) && (
          <IconButton
            label="Clear the filter and sort"
            onClick={() => {
              setDraft('')
              setFilter('')
              setSortDraft('')
              setSort('')
              setSkip(0)
            }}
          >
            <X className="size-4" />
          </IconButton>
        )}
        <Button size="sm" variant="secondary" type="submit">
          Find
        </Button>
      </form>

      {adding && (
        <DocumentEditor
          title="New document"
          initial={'{\n  \n}'}
          saveLabel="Insert"
          onCancel={() => setAdding(false)}
          onSave={(text) =>
            api.dbWriteDocument(serviceId, envId, { table, op: 'insert', document: text }).then(() => {
              toast.success(`Document inserted into ${meta?.name ?? table}`)
              setAdding(false)
              refresh()
            })
          }
        />
      )}

      {page.isError ? (
        <ErrorState message={errorMessage(page.error)} onRetry={() => void page.refetch()} />
      ) : !p ? (
        <SkeletonRows rows={6} />
      ) : p.documents.length === 0 ? (
        <p className="rounded-[14px] bg-surface-2/50 px-4 py-6 text-center text-[13px] text-fg-muted">
          {filter ? 'No document matches the filter.' : 'This collection is empty.'}
        </p>
      ) : (
        <ul className={cn('-mx-1 flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-1 pb-1', page.isFetching && 'opacity-70')}>
          {p.documents.map((d, i) => (
            <li key={docKey(d, i)}>
              <DocumentCard serviceId={serviceId} envId={envId} table={table} doc={d} editable={editable} onChanged={refresh} />
            </li>
          ))}
        </ul>
      )}

      {p && (skip > 0 || p.documents.length === PAGE) && (
        <div className="flex items-center justify-end gap-1.5 text-[12.5px] text-fg-muted tabular-nums">
          {count(skip + 1)}–{count(skip + p.documents.length)}
          {total >= 0 && ` of ${count(total)}`}
          <IconButton size="sm" label="Previous page" disabled={skip === 0} onClick={() => setSkip(Math.max(0, skip - PAGE))}>
            <ChevronLeft className="size-4" />
          </IconButton>
          <IconButton size="sm" label="Next page" disabled={p.documents.length < PAGE} onClick={() => setSkip(skip + PAGE)}>
            <ChevronRight className="size-4" />
          </IconButton>
        </div>
      )}
    </div>
  )
}

function docKey(d: MongoDocument, i: number): string {
  return d._id !== undefined ? JSON.stringify(d._id) : String(i)
}

/**
 * One document: its _id and fields in the shell's notation (ObjectId("…"), ISODate("…")), with
 * Edit and Delete. Editing is Extended JSON, the form MongoDB reads back exactly.
 */
export function DocumentCard({
  serviceId,
  envId,
  table,
  doc,
  editable,
  onChanged,
}: {
  serviceId: string
  envId: string
  table: string
  doc: MongoDocument
  editable: boolean
  onChanged: () => void
}) {
  const [editing, setEditing] = useState<string>()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [expand, setExpand] = useState<'auto' | 'all' | 'none'>('auto')
  const tooLarge = typeof doc.$serveraTooLarge === 'number' ? (doc.$serveraTooLarge as number) : null
  const id = JSON.stringify(doc._id)
  const remove = useMutation({
    mutationFn: () => api.dbWriteDocument(serviceId, envId, { table, op: 'delete', id }),
    meta: { silent: true },
    onSuccess: () => {
      toast.success('Document deleted')
      setConfirmDelete(false)
      onChanged()
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const load = useMutation({
    mutationFn: () => api.dbDocument(serviceId, envId, table, id),
    meta: { silent: true },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const full = load.data ?? (tooLarge === null ? doc : undefined)

  if (editing !== undefined) {
    return (
      <DocumentEditor
        title={`Edit ${shellText(doc._id)}`}
        initial={editing}
        saveLabel="Save"
        onCancel={() => setEditing(undefined)}
        onSave={(text) =>
          api.dbWriteDocument(serviceId, envId, { table, op: 'replace', id, document: text }).then(() => {
            toast.success('Document saved')
            setEditing(undefined)
            onChanged()
          })
        }
      />
    )
  }
  return (
    <div className="group rounded-[14px] bg-surface-2/60 shadow-[inset_0_0_0_1px_var(--border)]">
      <div className="flex items-center gap-2 border-b border-border py-1.5 pr-2 pl-4">
        <code className="min-w-0 truncate font-mono text-[12px] text-fg-muted">_id: {shellText(doc._id)}</code>
        <CopyButton value={idText(doc._id)} label="Copy the _id" />
        <span className="ml-auto flex items-center gap-0.5 opacity-60 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100">
          {full && (
            <IconButton size="sm" label={expand === 'all' ? 'Collapse all' : 'Expand all'} onClick={() => setExpand(expand === 'all' ? 'none' : 'all')}>
              {expand === 'all' ? <ChevronsDownUp className="size-3.5" /> : <ChevronsUpDown className="size-3.5" />}
            </IconButton>
          )}
          {full && <CopyButton value={JSON.stringify(full, null, 2)} label="Copy as JSON" />}
          {editable && full && (
            <IconButton size="sm" label="Edit" onClick={() => setEditing(JSON.stringify(full, null, 2))}>
              <Pencil className="size-3.5" />
            </IconButton>
          )}
          {editable && (
            <IconButton size="sm" label="Delete" onClick={() => setConfirmDelete(true)}>
              <Trash2 className="size-3.5" />
            </IconButton>
          )}
        </span>
      </div>
      {full ? (
        <JsonTree key={expand} expand={expand} value={omitId(full)} className="py-2 pr-4 pl-2" />
      ) : (
        <div className="flex items-center gap-3 px-4 py-3 text-[12.5px] text-fg-muted">
          Too large to list ({Math.round((tooLarge ?? 0) / 1024)} KB).
          <Button size="xs" variant="outline" loading={load.isPending} onClick={() => load.mutate()}>
            Open
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title="Delete this document?"
        description={`The document ${shellText(doc._id)} is removed from ${table}. A backup is the only way back.`}
        confirmLabel="Delete Document"
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </div>
  )
}

/** An _id as one pastes it: an ObjectId's hex, a string as it is, anything else as Extended JSON. */
function idText(id: unknown): string {
  if (typeof id === 'string') return id
  if (id && typeof id === 'object' && '$oid' in id) return String((id as { $oid: unknown }).$oid)
  return JSON.stringify(id)
}

function omitId(d: MongoDocument): MongoDocument {
  const rest = { ...d }
  delete rest._id
  return rest
}

function DocumentEditor({
  title,
  initial,
  saveLabel,
  onCancel,
  onSave,
}: {
  title: string
  initial: string
  saveLabel: string
  onCancel: () => void
  onSave: (text: string) => Promise<unknown>
}) {
  const [text, setText] = useState(initial)
  const [error, setError] = useState<string>()
  const save = useMutation({
    mutationFn: async () => {
      try {
        JSON.parse(text)
      } catch (e) {
        throw new Error(`This is not valid JSON: ${(e as Error).message}`, { cause: e })
      }
      return onSave(text)
    },
    meta: { silent: true },
    onError: (e) => setError(errorMessage(e)),
  })
  return (
    <div className="rounded-[14px] bg-surface-2/60 shadow-[inset_0_0_0_1.5px_var(--change)]">
      <div className="flex items-center gap-2 border-b border-border px-4 py-2">
        <p className="min-w-0 flex-1 truncate text-[13px] font-medium">{title}</p>
        <span className="text-[11.5px] text-fg-subtle">Extended JSON: {'{"$oid": …}'}, {'{"$date": …}'}</span>
      </div>
      <textarea
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          setError(undefined)
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault()
            save.mutate()
          }
          if (e.key === 'Escape') {
            e.stopPropagation()
            onCancel()
          }
        }}
        autoFocus
        spellCheck={false}
        aria-label="Document"
        rows={Math.min(18, Math.max(5, text.split('\n').length + 1))}
        className="block w-full resize-y bg-transparent px-4 py-3 font-mono text-[12.5px] leading-relaxed outline-none"
      />
      {error && <p className="px-4 pb-2 text-[12.5px] whitespace-pre-wrap text-danger">{error}</p>}
      <div className="flex justify-end gap-2 border-t border-border px-3 py-2">
        <Button size="sm" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button size="sm" variant="primary" loading={save.isPending} onClick={() => save.mutate()}>
          {saveLabel}
        </Button>
      </div>
    </div>
  )
}
