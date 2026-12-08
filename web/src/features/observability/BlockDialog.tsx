import { Check, ChevronDown, Plus } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Input } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import type { BlockKind, CanvasService, DashboardBlock } from '@/lib/types'
import { BlockBody } from './blocks'
import { BLOCK_KINDS, type BlockContext, kindInfo, newBlockId } from './catalog'

const selectClass =
  'flex h-10 w-full items-center gap-2.5 rounded-[11px] bg-[var(--field)] px-3 text-left text-[14px] shadow-[inset_0_0_0_1px_var(--border)] transition-colors hover:shadow-[inset_0_0_0_1px_var(--border-strong)] data-[state=open]:shadow-[inset_0_0_0_1px_var(--border-strong)]'

/** Add a block, or edit one: what it shows, for which services, under what name; with a live preview. */
export function BlockDialog({
  open,
  onOpenChange,
  initial,
  services,
  ctx,
  onSave,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  initial?: DashboardBlock
  services: CanvasService[]
  ctx: BlockContext
  onSave: (b: DashboardBlock) => void
}) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={initial ? 'Edit Block' : 'Add Block'} size="xl">
        {/* Mounted only while open, so the form starts from the block (or blank) each time. */}
        <BlockForm initial={initial} services={services} ctx={ctx} onSave={onSave} onCancel={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function BlockForm({
  initial,
  services,
  ctx,
  onSave,
  onCancel,
}: {
  initial?: DashboardBlock
  services: CanvasService[]
  ctx: BlockContext
  onSave: (b: DashboardBlock) => void
  onCancel: () => void
}) {
  const [kind, setKind] = useState<BlockKind>(initial?.kind ?? 'cpu')
  const [chosen, setChosen] = useState<string[]>(initial?.services ?? [])
  const [title, setTitle] = useState(initial?.title ?? kindInfo('cpu').label)
  const [titleTouched, setTitleTouched] = useState(!!initial)
  const [description, setDescription] = useState(initial?.description ?? '')
  const [showDescription, setShowDescription] = useState(!!initial?.description)
  const [query, setQuery] = useState(initial?.query ?? '')
  const [errorsOnly, setErrorsOnly] = useState(initial?.errorsOnly ?? false)
  const [status, setStatus] = useState(initial?.status ?? '')
  const info = kindInfo(kind)
  const perService = kind !== 'usage'

  const block: DashboardBlock = {
    id: initial?.id ?? 'preview',
    kind,
    title: title.trim() || info.label,
    description: description.trim() || undefined,
    services: perService && chosen.length ? chosen : undefined,
    wide: initial?.wide,
    query: kind === 'logs' ? query.trim() || undefined : undefined,
    errorsOnly: kind === 'logs' ? errorsOnly : undefined,
    status: kind === 'http_logs' ? status || undefined : undefined,
  }
  const serviceLabel =
    chosen.length === 0
      ? 'All services'
      : services
          .filter((s) => chosen.includes(s.service.id))
          .map((s) => s.service.name)
          .join(', ')
  const groups = [...new Set(BLOCK_KINDS.map((b) => b.group))]

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        onSave({ ...block, id: initial?.id ?? newBlockId() })
      }}
    >
      <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3">
        <MenuRoot>
          <MenuTrigger className={selectClass} aria-label="What the block shows">
            <span className="text-fg-muted [&>svg]:size-4">{info.icon}</span>
            <span className="flex-1 truncate">{info.label}</span>
            <ChevronDown className="size-4 text-fg-subtle" />
          </MenuTrigger>
          <MenuContent align="start" className="max-h-96 w-[var(--radix-dropdown-menu-trigger-width)] overflow-y-auto">
            {groups.map((g, gi) => (
              <div key={g}>
                {gi > 0 && <MenuSeparator />}
                <MenuLabel>{g}</MenuLabel>
                {BLOCK_KINDS.filter((b) => b.group === g).map((b) => (
                  <MenuItem
                    key={b.kind}
                    icon={b.icon}
                    onSelect={() => {
                      setKind(b.kind)
                      if (!titleTouched) setTitle(b.kind === 'logs' && errorsOnly ? 'Error Logs' : b.label)
                    }}
                  >
                    <span className="flex-1">{b.label}</span>
                    {b.kind === kind && <Check className="size-3.5" />}
                  </MenuItem>
                ))}
              </div>
            ))}
          </MenuContent>
        </MenuRoot>
        <MenuRoot>
          <MenuTrigger className={cn(selectClass, !perService && 'pointer-events-none opacity-50')} aria-label="Services">
            <span className={cn('flex-1 truncate', chosen.length === 0 && 'text-fg-muted')}>{serviceLabel}</span>
            <ChevronDown className="size-4 text-fg-subtle" />
          </MenuTrigger>
          <MenuContent align="end" className="w-[var(--radix-dropdown-menu-trigger-width)]">
            <MenuItem onSelect={() => setChosen([])}>
              <span className="flex-1">All services</span>
              {chosen.length === 0 && <Check className="size-3.5" />}
            </MenuItem>
            <MenuSeparator />
            {services.map((s) => {
              const on = chosen.includes(s.service.id)
              return (
                <MenuItem
                  key={s.service.id}
                  onSelect={() => setChosen((c) => (on ? c.filter((x) => x !== s.service.id) : [...c, s.service.id]))}
                >
                  <span className="flex-1">{s.service.name}</span>
                  {on && <Check className="size-3.5" />}
                </MenuItem>
              )
            })}
          </MenuContent>
        </MenuRoot>
      </div>

      {kind === 'logs' && (
        <div className="flex items-center gap-3">
          <Input placeholder="Text to look for, e.g. timeout" value={query} onChange={(e) => setQuery(e.target.value)} />
          <label className="flex shrink-0 items-center gap-2 text-[13px]">
            <input
              type="checkbox"
              checked={errorsOnly}
              onChange={(e) => {
                setErrorsOnly(e.target.checked)
                if (!titleTouched) setTitle(e.target.checked ? 'Error Logs' : 'Logs')
              }}
            />
            Errors only
          </label>
        </div>
      )}
      {kind === 'http_logs' && (
        <div className="flex gap-1.5">
          {[
            ['', 'All'],
            ['2xx', '2xx'],
            ['4xx', '4xx'],
            ['5xx', '5xx'],
          ].map(([v, label]) => (
            <button
              key={v}
              type="button"
              onClick={() => setStatus(v)}
              className={cn(
                'h-8 rounded-[9px] px-3 text-[13px] transition-colors',
                status === v ? 'bg-accent text-accent-fg' : 'bg-surface-2 text-fg-muted hover:text-fg',
              )}
            >
              {label}
            </button>
          ))}
        </div>
      )}

      <div className="rounded-[16px] border border-border bg-bg p-5">
        <p className="mb-3 text-[14px] font-semibold">{block.title}</p>
        <BlockBody block={block} ctx={ctx} height={200} />
      </div>

      <div className="flex flex-col gap-2 rounded-[12px] shadow-[inset_0_0_0_1px_var(--border)]">
        <div className="flex items-center gap-2 pr-2">
          <input
            aria-label="Title"
            value={title}
            onChange={(e) => {
              setTitle(e.target.value)
              setTitleTouched(true)
            }}
            maxLength={120}
            className="h-11 min-w-0 flex-1 bg-transparent px-4 text-[14px] outline-none"
          />
          {!showDescription && (
            <button
              type="button"
              onClick={() => setShowDescription(true)}
              className="inline-flex h-8 items-center gap-1.5 rounded-[8px] px-2.5 text-[13px] text-fg-muted hover:bg-surface-2 hover:text-fg"
            >
              <Plus className="size-3.5" /> Add Description
            </button>
          )}
        </div>
        {showDescription && (
          <input
            aria-label="Description"
            autoFocus={!initial}
            placeholder="What this block is for"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            maxLength={500}
            className="h-10 border-t border-border bg-transparent px-4 text-[13px] text-fg-muted outline-none"
          />
        )}
      </div>

      <DialogFooter>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary">
          {initial ? 'Save Block' : 'Add Block'}
        </Button>
      </DialogFooter>
    </form>
  )
}
