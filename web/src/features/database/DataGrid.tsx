import { ArrowDown, ArrowUp, KeyRound } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { isNumericType } from './format'

export interface GridColumn {
  name: string
  type?: string
  pk?: boolean
}

/**
 * A result as a table: a sticky header with each column's name and type, values in mono, NULL
 * told apart from an empty string, numbers to the right. Rows can be chosen; columns sorted.
 */
export function DataGrid({
  columns,
  rows,
  cut = [],
  onRow,
  selected,
  sort,
  onSort,
  marks,
  changed,
  className,
}: {
  columns: GridColumn[]
  rows: Array<Array<string | null>>
  cut?: Array<[number, number]>
  onRow?: (index: number) => void
  selected?: number
  sort?: { column: string; desc: boolean }
  onSort?: (column: string) => void
  /** Row states from staged changes: a row to update or delete shows it. */
  marks?: Record<number, 'update' | 'delete'>
  /** Cells holding a staged value, as "row:column". */
  changed?: Set<string>
  className?: string
}) {
  const isCut = new Set(cut.map(([r, c]) => `${r}:${c}`))
  return (
    <div className={cn('min-h-0 overflow-auto rounded-[14px] bg-surface-2/40 shadow-[inset_0_0_0_1px_var(--border)]', className)}>
      <table className="w-max min-w-full border-separate border-spacing-0 text-[12.5px]">
        <thead>
          <tr>
            {columns.map((c) => {
              const sorted = sort?.column === c.name
              return (
                <th
                  key={c.name}
                  scope="col"
                  className="sticky top-0 z-10 border-b border-border bg-surface/95 px-3 py-2 text-left align-bottom font-normal backdrop-blur"
                >
                  <button
                    type="button"
                    disabled={!onSort}
                    onClick={() => onSort?.(c.name)}
                    className={cn('group flex flex-col items-start gap-0.5 text-left', onSort && 'hover:text-fg')}
                    aria-sort={sorted ? (sort?.desc ? 'descending' : 'ascending') : undefined}
                  >
                    <span className="flex items-center gap-1 text-[12.5px] font-semibold whitespace-nowrap text-fg">
                      {c.pk && <KeyRound className="size-3 text-fg-subtle" aria-label="Primary key" />}
                      {c.name}
                      {sorted && (sort?.desc ? <ArrowDown className="size-3" /> : <ArrowUp className="size-3" />)}
                    </span>
                    {c.type && <span className="text-[11px] whitespace-nowrap text-fg-subtle">{c.type}</span>}
                  </button>
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr
              key={i}
              onClick={onRow ? () => onRow(i) : undefined}
              className={cn(
                onRow && 'cursor-pointer',
                selected === i ? 'bg-accent-soft' : onRow && 'hover:bg-surface-2',
                marks?.[i] === 'update' && 'bg-[color-mix(in_srgb,var(--change)_10%,transparent)]',
                marks?.[i] === 'delete' && 'bg-danger-soft line-through decoration-danger/50',
              )}
            >
              {row.map((v, j) => (
                <td
                  key={j}
                  className={cn(
                    'max-w-[320px] truncate border-b border-border/60 px-3 py-1.5 font-mono',
                    isNumericType(columns[j]?.type) && 'text-right tabular-nums',
                    changed?.has(`${i}:${j}`) && 'font-medium text-change',
                  )}
                  title={v ?? undefined}
                >
                  <Cell value={v} cut={isCut.has(`${i}:${j}`)} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function Cell({ value, cut }: { value: string | null; cut?: boolean }): ReactNode {
  if (value === null) return <span className="font-sans text-[11px] font-medium text-fg-subtle italic">NULL</span>
  if (value === '') return <span className="font-sans text-[11px] text-fg-subtle italic">empty</span>
  return (
    <>
      {value}
      {cut && <span className="text-fg-subtle">…</span>}
    </>
  )
}
