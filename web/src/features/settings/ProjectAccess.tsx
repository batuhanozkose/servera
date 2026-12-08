import { Search, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { cn } from '@/lib/cn'
import type { ProjectListItem } from '@/lib/types'

/**
 * Which projects a token reaches, as GitHub asks it for fine-grained tokens: one choice first
 * (every project, including future ones, or only some), and only then a searchable list.
 */
export function ProjectAccess({
  projects,
  value,
  onChange,
  only,
  onOnlyChange,
}: {
  projects: ProjectListItem[]
  value: string[]
  onChange: (ids: string[]) => void
  only: boolean
  onOnlyChange: (only: boolean) => void
}) {
  const [query, setQuery] = useState('')
  const q = query.trim().toLowerCase()
  const names = useMemo(() => new Map(projects.map((p) => [p.id, p.name])), [projects])
  // Chosen ones lead, then the rest by name; the search narrows both.
  const rows = useMemo(
    () =>
      [...projects]
        .filter((p) => !q || p.name.toLowerCase().includes(q))
        .sort((a, b) => Number(value.includes(b.id)) - Number(value.includes(a.id)) || a.name.localeCompare(b.name)),
    [projects, q, value],
  )
  const toggle = (id: string) => onChange(value.includes(id) ? value.filter((x) => x !== id) : [...value, id])

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="mb-2 text-[13px] font-medium">Project access</legend>
      <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Project access">
        {(
          [
            [false, 'All projects', 'Including projects created later'],
            [true, 'Only selected', 'Choose the projects it can reach'],
          ] as const
        ).map(([o, title, note]) => (
          <button
            key={title}
            type="button"
            role="radio"
            aria-checked={only === o}
            onClick={() => {
              onOnlyChange(o)
              if (!o) onChange([])
            }}
            className={cn(
              'flex items-start gap-3 rounded-[12px] px-3.5 py-3 text-left transition-[background-color,box-shadow] duration-150',
              only === o ? 'bg-surface shadow-[inset_0_0_0_1.5px_var(--fg)]' : 'bg-surface/40 shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface/70',
            )}
          >
            <span
              aria-hidden
              className={cn(
                'mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full',
                only === o ? 'bg-accent' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
              )}
            >
              {only === o && <span className="size-1.5 rounded-full bg-accent-fg" />}
            </span>
            <span>
              <span className="block text-[13.5px] font-medium">{title}</span>
              <span className="block text-[12px] text-fg-muted">{note}</span>
            </span>
          </button>
        ))}
      </div>

      {only && (
        <div className="overflow-hidden rounded-[12px] bg-surface shadow-[inset_0_0_0_1px_var(--border-strong)] animate-expand">
          <div className="relative border-b border-border">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
            <input
              autoFocus
              aria-label="Search projects"
              placeholder={`Search ${projects.length} projects`}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="h-10 w-full bg-transparent pr-3 pl-8.5 text-[13px] outline-none placeholder:text-fg-subtle"
            />
          </div>
          {value.length > 0 && (
            <ul className="flex flex-wrap gap-1.5 border-b border-border px-3 py-2.5" aria-label="Selected projects">
              {value.map((id) => (
                <li key={id}>
                  <button
                    type="button"
                    onClick={() => toggle(id)}
                    aria-label={`Remove ${names.get(id) ?? id}`}
                    className="inline-flex h-6 items-center gap-1 rounded-full bg-surface-3 pr-1.5 pl-2.5 text-[12px] font-medium hover:bg-surface-3/70"
                  >
                    {names.get(id) ?? id.slice(0, 8)}
                    <X className="size-3 text-fg-muted" />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <ul className="max-h-56 overflow-y-auto p-1" role="listbox" aria-multiselectable aria-label="Projects">
            {rows.map((p) => {
              const on = value.includes(p.id)
              return (
                <li key={p.id}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={on}
                    onClick={() => toggle(p.id)}
                    className="flex h-9 w-full items-center gap-3 rounded-[8px] px-2.5 text-left text-[13px] hover:bg-surface-2"
                  >
                    <CheckboxMark checked={on} />
                    <span className="min-w-0 flex-1 truncate">{p.name}</span>
                    <span className="text-[11.5px] text-fg-subtle">{(p.preview ?? []).length} services</span>
                  </button>
                </li>
              )
            })}
            {rows.length === 0 && <li className="px-3 py-6 text-center text-[12.5px] text-fg-muted">No project matches “{query}”.</li>}
          </ul>
        </div>
      )}
    </fieldset>
  )
}
