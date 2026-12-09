import { Braces, Check, ChevronRight, Ellipsis, Eye, EyeOff, FileText, Pencil, Plus, Search, Trash2, TriangleAlert, X } from 'lucide-react'
import { useMemo, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { EmptyState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'
import { isValidKey, parseDotenv, toDotenv } from '@/lib/dotenv'
import type { Variable, VariablesPatch } from '@/lib/types'
import { splitReferences } from '@/lib/references'
import { ReferenceInput, useReferences, type ReferenceContext, type ReferenceInputHandle } from './ReferenceInput'

// The server's reference syntax (vars.go refRe): ${{service.VAR}}, ${{shared.VAR}}, and ${{VAR}} for
// the service's own variables and the ones Servera provides (Railway's imports use these).
const REF_RE = /\$\{\{\s*(?:[^{}]+?\.)?[A-Za-z_][A-Za-z0-9_]*\s*\}\}/

export interface VariablesEditorProps {
  variables: Variable[]
  /** Final values after reference expansion (service variables only). */
  resolved?: Record<string, string>
  warnings?: string[]
  onPatch: (patch: VariablesPatch) => Promise<unknown>
  saving: boolean
  /** Where the values are written, for reference autocomplete and highlighting. */
  references?: ReferenceContext
  emptyHint: string
  /** Variables changed since the running deployment, marked in blue. */
  changed?: Record<string, 'added' | 'edited' | 'removed'>
  /** The noun after the count, e.g. "Shared Variables". */
  title?: string
  /** An (i) beside the title, for what this list is. */
  info?: ReactNode
  /** Names of the variables Servera provides the service (values in resolved). */
  provided?: string[]
  /** How another service refers to this one, e.g. "api" in ${{api.NAME}}. */
  slug?: string
}

export function VariablesEditor({
  variables,
  resolved,
  warnings,
  onPatch,
  saving,
  references,
  emptyHint,
  changed,
  title,
  info,
  provided,
  slug,
}: VariablesEditorProps) {
  const [raw, setRaw] = useState(false)
  const [revealAll, setRevealAll] = useState(false)
  const [filter, setFilter] = useState('')
  const [searching, setSearching] = useState(false)
  const [adding, setAdding] = useState(false)
  const sorted = useMemo(() => [...variables].sort((a, b) => a.key.localeCompare(b.key)), [variables])
  const visible = filter
    ? sorted.filter((v) => v.key.toLowerCase().includes(filter.toLowerCase()))
    : sorted

  if (raw) {
    return (
      <RawEditor
        variables={variables}
        references={references}
        saving={saving}
        onCancel={() => setRaw(false)}
        onSave={async (patch) => {
          await onPatch(patch)
          setRaw(false)
        }}
      />
    )
  }

  return (
    <div className="flex flex-col gap-4">
      {warnings && warnings.length > 0 && (
        <ul className="flex flex-col gap-1 rounded-[14px] bg-warning-soft px-4 py-3" role="status">
          {warnings.map((w) => (
            <li key={w} className="flex items-start gap-1.5 text-xs text-warning">
              <TriangleAlert className="mt-0.5 size-3 shrink-0" />
              {w}
            </li>
          ))}
        </ul>
      )}
      <div className={cn('flex h-9 items-center gap-2', variables.length === 0 && !adding && 'hidden')}>
        {searching || filter ? (
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
            <Input
              aria-label="Filter variables"
              placeholder="Filter variables"
              autoFocus
              className="pl-8"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              onBlur={() => !filter && setSearching(false)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  e.stopPropagation()
                  setFilter('')
                  setSearching(false)
                }
              }}
            />
          </div>
        ) : (
          <div className="flex min-w-0 flex-1 items-center gap-1">
            <h3 className="mr-1 truncate text-[15px] font-semibold tracking-tight">
              {variables.length} {title ?? (variables.length === 1 ? 'Variable' : 'Variables')}
            </h3>
            {info}
            {variables.length > 0 && (
              <IconButton label="Search variables" onClick={() => setSearching(true)}>
                <Search className="size-4" />
              </IconButton>
            )}
          </div>
        )}
        <div className="flex h-9 items-center rounded-[11px] bg-surface-2 p-0.5">
          <Tooltip content={revealAll ? 'Hide values' : 'Show values'}>
            <button
              type="button"
              aria-label={revealAll ? 'Hide all values' : 'Reveal all values'}
              aria-pressed={revealAll}
              onClick={() => setRevealAll((r) => !r)}
              className={cn(
                'inline-flex h-8 w-9 items-center justify-center rounded-[9px] transition-colors',
                revealAll ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg',
              )}
            >
              {revealAll ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </button>
          </Tooltip>
          <span aria-hidden className="mx-0.5 h-4 w-px bg-border-strong" />
          <button
            type="button"
            onClick={() => setRaw(true)}
            className="inline-flex h-8 items-center gap-2 rounded-[9px] px-3 text-[13.5px] font-medium text-fg hover:bg-surface-3"
          >
            <FileText className="size-3.5" />
            Edit as Text
          </button>
        </div>
        <Button size="md" variant="primary" icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
          New Variable
        </Button>
      </div>

      {adding && (
        <VariableForm
          existingKeys={variables.map((v) => v.key)}
          references={references}
          saving={saving}
          onCancel={() => setAdding(false)}
          onSave={async (key, value) => {
            await onPatch({ set: { [key]: value } })
            setAdding(false)
          }}
        />
      )}

      {variables.length === 0 && !adding ? (
        <EmptyState
          icon={<Braces className="size-5" />}
          title="No variables yet"
          description={emptyHint}
          action={
            <div className="flex gap-2">
              <Button onClick={() => setRaw(true)}>Paste a .env file</Button>
              <Button variant="primary" onClick={() => setAdding(true)}>
                New Variable
              </Button>
            </div>
          }
        />
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
          {visible.map((v) => (
            <VariableRow
              key={v.id}
              variable={v}
              resolved={resolved?.[v.key]}
              revealAll={revealAll}
              change={changed?.[v.key]}
              references={references}
              saving={saving}
              onSave={(value) => onPatch({ set: { [v.key]: value } })}
              onDelete={() => onPatch({ remove: [v.key] })}
            />
          ))}
          {Object.entries(changed ?? {})
            .filter(([k, c]) => c === 'removed' && (!filter || k.toLowerCase().includes(filter.toLowerCase())))
            .map(([k]) => (
              <li
                key={`removed:${k}`}
                className="flex min-h-[52px] items-center gap-4 bg-change-soft px-5 py-3.5"
                title="Removed, not deployed yet: the running deployment still has it"
              >
                <span className="w-[38%] shrink-0 truncate font-mono text-[13px] font-medium text-change line-through">
                  {k}
                </span>
                <span className="text-[12px] font-medium text-change">Removed</span>
              </li>
            ))}
          {visible.length === 0 && variables.length > 0 && (
            <li className="px-5 py-8 text-center text-[13px] text-fg-muted">No variables match “{filter}”.</li>
          )}
        </ul>
      )}

      {provided && provided.length > 0 && resolved && (
        <ProvidedVariables names={provided} values={resolved} revealAll={revealAll} filter={filter} slug={slug} />
      )}
    </div>
  )
}

/**
 * The variables Servera sets on the service at every deploy: its private and public names, ids,
 * Railway's names for imported apps, a bucket's credentials. Read-only, referenced like any other.
 */
function ProvidedVariables({
  names,
  values,
  revealAll,
  filter,
  slug,
}: {
  names: string[]
  values: Record<string, string>
  revealAll: boolean
  filter: string
  slug?: string
}) {
  const [open, setOpen] = useState(false)
  const shown = filter ? names.filter((n) => n.toLowerCase().includes(filter.toLowerCase())) : names
  const expanded = open || (!!filter && shown.length > 0)
  return (
    <section>
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-expanded={expanded}
        className="flex items-center gap-1.5 rounded-[8px] px-1 py-1 text-[13px] font-medium text-fg-muted transition-colors hover:text-fg"
      >
        <ChevronRight className={cn('size-3.5 transition-transform', expanded && 'rotate-90')} />
        {names.length} provided by Servera
      </button>
      {expanded && (
        <div className="mt-2 flex flex-col gap-2">
          <p className="px-1 text-[12.5px] leading-snug text-fg-muted">
            Set on every deploy. Reference one as {'${{NAME}}'} here
            {slug ? <>, or as {`\${{${slug}.NAME}}`} from another service</> : null}. The RAILWAY_ names are the same values, so
            apps imported from Railway keep working.
          </p>
          <ul className="divide-y divide-border overflow-hidden rounded-[18px] bg-surface-2/60">
            {shown.map((n) => (
              <ProvidedRow key={n} name={n} value={values[n] ?? ''} revealAll={revealAll} />
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

function ProvidedRow({ name, value, revealAll }: { name: string; value: string; revealAll: boolean }) {
  const [revealed, setRevealed] = useState(false)
  const show = revealed || revealAll
  return (
    <li className="group flex min-h-[44px] items-start gap-4 px-5 py-3">
      <span className="w-[38%] shrink-0 truncate pt-0.5 font-mono text-[13px] text-fg-muted" title={name}>
        {name}
      </span>
      <p
        className={cn('min-w-0 flex-1 cursor-pointer pt-0.5 font-mono text-[13px] break-all', show ? 'text-fg' : 'text-fg-subtle')}
        onClick={() => !window.getSelection()?.toString() && setRevealed((r) => !r)}
        title={show ? undefined : 'Click to show'}
      >
        {show ? value || <span className="italic">empty</span> : '•••••••••'}
      </p>
      <div className="-my-1 shrink-0 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100">
        <CopyButton value={value} label={`Copy ${name}`} />
      </div>
    </li>
  )
}

function VariableRow({
  variable,
  resolved,
  revealAll,
  change,
  references,
  saving,
  onSave,
  onDelete,
}: {
  variable: Variable
  resolved?: string
  revealAll: boolean
  change?: 'added' | 'edited' | 'removed'
  references?: ReferenceContext
  saving: boolean
  onSave: (value: string) => Promise<unknown>
  onDelete: () => Promise<unknown>
}) {
  const [revealed, setRevealed] = useState(false)
  const [editing, setEditing] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const show = revealed || revealAll
  const isRef = REF_RE.test(variable.value)

  if (editing) {
    return (
      <li className="p-3">
        <VariableForm
          fixedKey={variable.key}
          initialValue={variable.value}
          references={references}
          saving={saving}
          onCancel={() => setEditing(false)}
          onSave={async (_k, value) => {
            await onSave(value)
            setEditing(false)
          }}
        />
      </li>
    )
  }

  return (
    <li
      className={cn(
        'group relative flex min-h-[52px] items-start gap-4 px-5 py-3.5 transition-colors',
        change ? 'bg-change-soft hover:bg-change-soft' : 'hover:bg-surface-3/40',
      )}
      title={change ? `${change === 'added' ? 'Added' : 'Edited'}, not deployed yet` : undefined}
    >
      <span
        className={cn('w-[38%] shrink-0 truncate pt-0.5 font-mono text-[13px] font-medium', change && 'text-change')}
        title={variable.key}
      >
        {variable.key}
      </span>
      <div
        className="min-w-0 flex-1 cursor-pointer pt-0.5"
        onClick={() => !window.getSelection()?.toString() && setRevealed((r) => !r)}
        title={show ? undefined : 'Click to show'}
      >
        <p
          className={cn(
            'font-mono text-[13px] break-all',
            change ? 'text-change' : show ? 'text-fg' : 'text-fg-subtle',
          )}
        >
          {show ? variable.value ? <ReferencedValue value={variable.value} references={references} /> : <span className="text-fg-subtle italic">empty</span> : '•••••••••'}
        </p>
        {show && isRef && resolved !== undefined && resolved !== variable.value && (
          <p className="mt-0.5 font-mono text-[11.5px] break-all text-fg-muted">
            <span className="text-fg-subtle">→ </span>
            {resolved}
          </p>
        )}
        {isRef && !show && <span className="text-[11px] text-accent-text">reference</span>}
      </div>
      <div className="-my-1 flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100">
        <CopyButton value={resolved ?? variable.value} label={`Copy ${variable.key}`} />
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton size="sm" label={`${variable.key} actions`} tooltip={false}>
              <Ellipsis className="size-4" />
            </IconButton>
          </MenuTrigger>
          <MenuContent align="end">
            <MenuItem icon={show ? <EyeOff /> : <Eye />} onSelect={() => setRevealed((r) => !r)}>
              {show ? 'Hide Value' : 'Show Value'}
            </MenuItem>
            <MenuItem icon={<Pencil />} onSelect={() => setEditing(true)}>
              Edit
            </MenuItem>
            <MenuSeparator />
            <MenuItem icon={<Trash2 />} danger onSelect={() => setConfirmDelete(true)}>
              Delete…
            </MenuItem>
          </MenuContent>
        </MenuRoot>
      </div>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete ${variable.key}?`}
        description="The variable is removed from the next deployment."
        confirmLabel="Delete variable"
        danger
        loading={deleting}
        onConfirm={() => {
          setDeleting(true)
          void onDelete()
            .then(() => setConfirmDelete(false))
            .catch(() => undefined)
            .finally(() => setDeleting(false))
        }}
      />
    </li>
  )
}

function VariableForm({
  fixedKey,
  initialValue = '',
  existingKeys = [],
  references,
  saving,
  onCancel,
  onSave,
}: {
  fixedKey?: string
  initialValue?: string
  existingKeys?: string[]
  references?: ReferenceContext
  saving: boolean
  onCancel: () => void
  onSave: (key: string, value: string) => Promise<unknown>
}) {
  const [key, setKey] = useState(fixedKey ?? '')
  const [value, setValue] = useState(initialValue)
  const [touched, setTouched] = useState(false)
  const field = useRef<ReferenceInputHandle>(null)
  const k = (fixedKey ?? key).trim()
  const keyError = !fixedKey
    ? !k
      ? 'Name is required'
      : !isValidKey(k)
        ? 'Use letters, digits and underscores; do not start with a digit'
        : existingKeys.includes(k)
          ? 'A variable with this name exists; edit it instead'
          : null
    : null

  const formRef = useRef<HTMLFormElement>(null)
  return (
    <form
      ref={formRef}
      className="flex flex-col gap-3 rounded-[14px] bg-surface p-4 shadow-[0_0_0_1px_var(--border-strong)]"
      onSubmit={(e) => {
        e.preventDefault()
        setTouched(true)
        if (keyError) return
        void onSave(k, value).catch(() => undefined)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation()
          onCancel()
        }
      }}
    >
      <div className="flex items-start gap-2">
        {fixedKey ? (
          <span className="w-[38%] shrink-0 truncate pt-1.5 font-mono text-[12.5px]">{fixedKey}</span>
        ) : (
          <div className="w-[38%] shrink-0">
            <Input
              aria-label="Variable name"
              placeholder="VARIABLE_NAME"
              autoFocus
              spellCheck={false}
              className="font-mono"
              aria-invalid={(touched && !!keyError) || undefined}
              value={key}
              onChange={(e) => setKey(e.target.value.replace(/\s/g, '_'))}
            />
            {touched && keyError && <p className="mt-1 text-[11px] text-danger">{keyError}</p>}
          </div>
        )}
        <ReferenceInput
          ref={field}
          ariaLabel="Value"
          placeholder={references ? 'Value, or type $ to reference a variable' : 'Value'}
          autoFocus={!!fixedKey}
          className="min-w-0 flex-1"
          value={value}
          onChange={setValue}
          context={references}
          onEnter={() => formRef.current?.requestSubmit()}
          trailing={
            references && (
              <Tooltip content="Reference a variable">
                <button
                  type="button"
                  aria-label="Reference a variable"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => field.current?.startReference()}
                  className="inline-flex size-7 items-center justify-center rounded-[6px] text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
                >
                  <Braces className="size-3.5" />
                </button>
              </Tooltip>
            )
          }
        />
      </div>
      <div className="flex items-center justify-between gap-2">
        <span className="px-1 text-[11.5px] text-fg-subtle">
          {references ? (
            <>
              <kbd className="font-mono">$</kbd> to reference · <kbd className="font-mono">Shift ↵</kbd> new line
            </>
          ) : null}
        </span>
        <div className="flex gap-1.5">
          <Button size="sm" variant="ghost" icon={<X className="size-3.5" />} onClick={onCancel}>
            Cancel
          </Button>
          <Button size="sm" type="submit" variant="primary" icon={<Check className="size-3.5" />} loading={saving}>
            {fixedKey ? 'Save' : 'Add'}
          </Button>
        </div>
      </div>
    </form>
  )
}

function RawEditor({
  variables,
  references,
  saving,
  onCancel,
  onSave,
}: {
  variables: Variable[]
  references?: ReferenceContext
  saving: boolean
  onCancel: () => void
  onSave: (patch: VariablesPatch) => Promise<void>
}) {
  const current = useMemo(() => Object.fromEntries(variables.map((v) => [v.key, v.value])), [variables])
  const [text, setText] = useState(() => toDotenv(current))
  const parsed = useMemo(() => parseDotenv(text), [text])
  const set: Record<string, string> = {}
  for (const [k, v] of Object.entries(parsed.values)) if (current[k] !== v) set[k] = v
  const remove = Object.keys(current).filter((k) => !(k in parsed.values))
  const changes = Object.keys(set).length + remove.length

  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px] text-fg-muted">
        Edit all variables as a <span className="font-mono">.env</span> file. Paste one in to bulk import. Lines removed
        here are deleted.
      </p>
      <ReferenceInput
        ariaLabel="Variables in .env format"
        autoFocus
        multiline
        rows={16}
        value={text}
        onChange={setText}
        context={references}
      />
      {parsed.errors.length > 0 && (
        <ul className="flex flex-col gap-0.5 text-xs text-danger" role="alert">
          {parsed.errors.map((e) => (
            <li key={e}>{e}</li>
          ))}
        </ul>
      )}
      <div className="flex items-center justify-between">
        <span className="text-xs text-fg-muted">
          {changes === 0
            ? 'No changes'
            : `${Object.keys(set).length} to add or update, ${remove.length} to delete`}
        </span>
        <div className="flex gap-2">
          <Button variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
          <Button
            variant="primary"
            loading={saving}
            disabled={changes === 0 || parsed.errors.length > 0}
            onClick={() => void onSave({ set, remove }).catch(() => undefined)}
          >
            Save changes
          </Button>
        </div>
      </div>
    </div>
  )
}

/** A value with its ${{…}} references marked, amber when one points at nothing known. */
function ReferencedValue({ value, references }: { value: string; references?: ReferenceContext }) {
  const { refs, known } = useReferences(references)
  return (
    <>
      {splitReferences(value, refs ? known : undefined).map((p, i) =>
        p.ref ? (
          <span
            key={i}
            title={p.known ? undefined : 'Points at no variable in this environment'}
            className={cn(
              'rounded-[4px] px-0.5 [box-decoration-break:clone]',
              p.known ? 'bg-[color-mix(in_srgb,var(--fg)_10%,transparent)]' : 'bg-warning-soft text-warning',
            )}
          >
            {p.text}
          </span>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </>
  )
}
