import * as DM from '@radix-ui/react-dropdown-menu'
import { ArrowLeft, Braces, ChevronRight, Globe2 } from 'lucide-react'
import { useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { useSharedVariables, useVariables } from '@/lib/queries'
import type { Service, SourceConfig } from '@/lib/types'

export type ReferenceSource =
  | { kind: 'shared'; projectId: string; environmentId: string }
  | { kind: 'service'; service: Service; source?: SourceConfig; environmentId: string }

/** Variables every service provides without defining them. */
const PROVIDED = ['SERVERA_PRIVATE_DOMAIN', 'SERVERA_PUBLIC_DOMAIN', 'SERVERA_SERVICE_NAME']

const itemClass =
  'flex h-8 cursor-default items-center gap-2 rounded-md px-2 text-[13px] outline-none select-none data-[highlighted]:bg-surface-2'

/** Inserts ${{service.VAR}} / ${{shared.VAR}} references into a variable value. */
export function ReferencePicker({ sources, onPick }: { sources: ReferenceSource[]; onPick: (ref: string) => void }) {
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState<ReferenceSource | null>(null)
  return (
    <DM.Root
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) setActive(null)
      }}
    >
      <DM.Trigger asChild>
        <Button size="sm" variant="ghost" icon={<Braces className="size-3.5" />}>
          Add Reference
        </Button>
      </DM.Trigger>
      <DM.Portal>
        <DM.Content
          align="start"
          sideOffset={6}
          className="z-50 max-h-80 w-72 overflow-y-auto rounded-[12px] bg-material p-1.5 shadow-pop backdrop-blur-xl animate-fade-in"
        >
          {!active ? (
            <>
              <DM.Label className="px-2 pt-1.5 pb-1 text-[11px] font-medium tracking-wide text-fg-subtle uppercase">
                Reference a variable from
              </DM.Label>
              {sources.map((s) => (
                <DM.Item
                  key={s.kind === 'shared' ? 'shared' : s.service.id}
                  className={itemClass}
                  onSelect={(e) => {
                    e.preventDefault()
                    setActive(s)
                  }}
                >
                  {s.kind === 'shared' ? (
                    <span className="inline-flex size-6 items-center justify-center rounded-md border border-border bg-surface-2">
                      <Globe2 className="size-3.5 text-fg-muted" />
                    </span>
                  ) : (
                    <ServiceIcon service={s.service} source={s.source} size="sm" />
                  )}
                  <span className="flex-1 truncate">{s.kind === 'shared' ? 'Shared variables' : s.service.name}</span>
                  <ChevronRight className="size-3.5 text-fg-subtle" />
                </DM.Item>
              ))}
            </>
          ) : (
            <>
              <DM.Item
                className={itemClass}
                onSelect={(e) => {
                  e.preventDefault()
                  setActive(null)
                }}
              >
                <ArrowLeft className="size-3.5 text-fg-muted" />
                <span className="text-fg-muted">{active.kind === 'shared' ? 'Shared variables' : active.service.name}</span>
              </DM.Item>
              <DM.Separator className="my-1 h-px bg-border" />
              {active.kind === 'shared' ? (
                <SharedKeys source={active} onPick={onPick} />
              ) : (
                <ServiceKeys source={active} onPick={onPick} />
              )}
            </>
          )}
        </DM.Content>
      </DM.Portal>
    </DM.Root>
  )
}

function KeyItems({ keys, scope, onPick, loading }: { keys: string[]; scope: string; onPick: (r: string) => void; loading: boolean }) {
  if (loading) return <p className="px-2 py-2 text-xs text-fg-muted">Loading…</p>
  if (!keys.length) return <p className="px-2 py-2 text-xs text-fg-muted">No variables.</p>
  return (
    <>
      {keys.map((k) => (
        <DM.Item key={k} className={itemClass} onSelect={() => onPick(`\${{${scope}.${k}}}`)}>
          <span className="truncate font-mono text-[12px]">{k}</span>
        </DM.Item>
      ))}
    </>
  )
}

function ServiceKeys({ source, onPick }: { source: Extract<ReferenceSource, { kind: 'service' }>; onPick: (r: string) => void }) {
  const q = useVariables(source.service.id, source.environmentId)
  const own = q.data?.variables.map((v) => v.key).sort() ?? []
  const keys = [...own, ...PROVIDED.filter((p) => !own.includes(p))]
  return <KeyItems keys={keys} scope={source.service.slug} onPick={onPick} loading={q.isPending} />
}

function SharedKeys({ source, onPick }: { source: Extract<ReferenceSource, { kind: 'shared' }>; onPick: (r: string) => void }) {
  const q = useSharedVariables(source.projectId, source.environmentId)
  const keys = q.data?.variables.map((v) => v.key).sort() ?? []
  return <KeyItems keys={keys} scope="shared" onPick={onPick} loading={q.isPending} />
}
