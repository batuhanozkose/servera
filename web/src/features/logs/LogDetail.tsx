import * as RT from '@radix-ui/react-tabs'
import { ChevronDown, ChevronRight, ChevronUp, Copy, Ellipsis, Expand, Link2, Minimize2, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import type { LogRecord } from '@/lib/types'
import { asJSON, levelColor, levelLabel, stamp } from './logFormat'

const copy = (text: string, what: string) =>
  void navigator.clipboard.writeText(text).then(() => toast.success(`${what} copied`), () => toast.error('Could not copy'))

const iconBtn =
  'inline-flex size-9 items-center justify-center rounded-[10px] text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)] transition-colors hover:bg-surface-2 hover:text-fg disabled:opacity-40 [&>svg]:size-4'

/** One line in full: its fields, its metadata, its raw form; with the way to the lines around it. */
export function LogDetail({
  log,
  meta,
  permalink,
  expanded,
  onExpand,
  onPrev,
  onNext,
  onClose,
  onContext,
}: {
  log: LogRecord
  meta: { projectId: string; environmentId: string }
  permalink: string
  expanded: boolean
  onExpand: () => void
  onPrev?: () => void
  onNext?: () => void
  onClose: () => void
  onContext: () => void
}) {
  const [showMeta, setShowMeta] = useState(false)
  const json = JSON.stringify(asJSON(log, meta), null, 2)
  const attrs = Object.entries(log.attributes ?? {})
  const metaRows: Array<[string, string]> = [
    ['service', `${log.service} (${log.serviceId})`],
    ['deployment', log.deploymentId ?? '–'],
    ['replica', log.replica || '–'],
    ['stream', log.stream],
    ['environment', meta.environmentId],
    ['project', meta.projectId],
  ]

  return (
    <aside className="flex h-full min-w-0 flex-col border-l border-border bg-bg" aria-label="Log line">
      <div className="flex items-center gap-2 px-5 pt-4">
        <div className="flex">
          <button type="button" aria-label="Previous line" disabled={!onPrev} onClick={onPrev} className={cn(iconBtn, 'rounded-r-none')}>
            <ChevronUp />
          </button>
          <button type="button" aria-label="Next line" disabled={!onNext} onClick={onNext} className={cn(iconBtn, '-ml-px rounded-l-none')}>
            <ChevronDown />
          </button>
        </div>
        <button type="button" aria-label={expanded ? 'Back to the list' : 'Full width'} onClick={onExpand} className={iconBtn}>
          {expanded ? <Minimize2 /> : <Expand />}
        </button>
        <div className="ml-auto flex items-center gap-2">
          <button
            type="button"
            onClick={onContext}
            className="inline-flex h-9 items-center rounded-[10px] px-3.5 text-[13px] font-medium shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2"
          >
            View in Context
          </button>
          <MenuRoot>
            <MenuTrigger aria-label="More" className={iconBtn}>
              <Ellipsis />
            </MenuTrigger>
            <MenuContent align="end">
              <MenuItem icon={<Copy />} onSelect={() => copy(json, 'Log')}>
                Copy Log as JSON
              </MenuItem>
              <MenuItem icon={<Link2 />} onSelect={() => copy(permalink, 'Permalink')}>
                Copy Permalink
              </MenuItem>
            </MenuContent>
          </MenuRoot>
          <button type="button" aria-label="Close" onClick={onClose} className={iconBtn}>
            <X />
          </button>
        </div>
      </div>

      <div className="px-5 pt-5">
        <p className="text-[13px] text-fg-muted">{log.service}</p>
        <div className="mt-1 flex items-center gap-2.5">
          <h2 className="font-mono text-[20px] font-semibold tabular-nums">{stamp(log.ts)}</h2>
          <span
            className="rounded-[7px] px-2 py-0.5 text-[12px] font-semibold"
            style={{ color: levelColor[log.level], background: `color-mix(in srgb, ${levelColor[log.level]} 16%, transparent)` }}
          >
            {levelLabel[log.level]}
          </span>
        </div>
      </div>

      <RT.Root defaultValue="attributes" className="flex min-h-0 flex-1 flex-col">
        <RT.List className="mt-4 flex gap-5 border-b border-border px-5">
          {[
            ['attributes', 'Attributes'],
            ['raw', 'Raw Data'],
          ].map(([v, l]) => (
            <RT.Trigger
              key={v}
              value={v}
              className="-mb-px border-b-2 border-transparent pb-2.5 text-[13.5px] font-medium text-fg-muted data-[state=active]:border-fg data-[state=active]:text-fg"
            >
              {l}
            </RT.Trigger>
          ))}
        </RT.List>
        <RT.Content value="attributes" className="min-h-0 flex-1 overflow-y-auto p-5 focus:outline-none">
          <div className="group relative rounded-[12px] bg-surface-2/60 p-4 pr-12 font-mono text-[13px] break-all whitespace-pre-wrap">
            {log.message}
            <button
              type="button"
              aria-label="Copy message"
              onClick={() => copy(log.message, 'Message')}
              className="absolute top-3 right-3 inline-flex size-7 items-center justify-center rounded-[8px] text-fg-muted hover:bg-surface-3 hover:text-fg"
            >
              <Copy className="size-3.5" />
            </button>
          </div>
          {attrs.length > 0 && (
            <table className="mt-4 w-full overflow-hidden rounded-[12px] text-[13px] shadow-[inset_0_0_0_1px_var(--border)]">
              <thead>
                <tr className="text-left text-[12px] text-fg-muted">
                  <th className="w-2/5 px-4 py-2 font-medium">Name</th>
                  <th className="px-4 py-2 font-medium">Value</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border border-t border-border font-mono">
                {attrs.map(([k, v]) => (
                  <tr key={k}>
                    <td className="px-4 py-2 align-top text-fg-muted">{k}</td>
                    <td className="px-4 py-2 break-all">{typeof v === 'string' ? v : JSON.stringify(v)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <button
            type="button"
            onClick={() => setShowMeta((m) => !m)}
            className="mt-4 inline-flex items-center gap-1 text-[13px] font-medium text-fg-muted hover:text-fg"
          >
            <ChevronRight className={cn('size-4 transition-transform', showMeta && 'rotate-90')} />
            Servera metadata
          </button>
          {showMeta && (
            <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 rounded-[12px] bg-surface-2/60 p-4 font-mono text-[12px]">
              {metaRows.map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-fg-muted">{k}</dt>
                  <dd className="break-all">{v}</dd>
                </div>
              ))}
            </dl>
          )}
        </RT.Content>
        <RT.Content value="raw" className="relative min-h-0 flex-1 overflow-y-auto p-5 focus:outline-none">
          <pre className="rounded-[12px] bg-surface-2/60 p-4 font-mono text-[12.5px] leading-relaxed break-all whitespace-pre-wrap">{json}</pre>
          <button
            type="button"
            aria-label="Copy JSON"
            onClick={() => copy(json, 'Log')}
            className="absolute top-8 right-8 inline-flex size-8 items-center justify-center rounded-[8px] text-fg-muted hover:bg-surface-3 hover:text-fg"
          >
            <Copy className="size-4" />
          </button>
        </RT.Content>
      </RT.Root>
    </aside>
  )
}
