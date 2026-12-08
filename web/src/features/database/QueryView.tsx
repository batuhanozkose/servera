import { useMutation } from '@tanstack/react-query'
import { Archive, History, Play } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Switch } from '@/components/ui/Input'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { modKey } from '@/lib/platform'
import type { DBResultSet } from '@/lib/types'
import { DataGrid } from './DataGrid'
import { count, queryHistory, remember } from './format'

/**
 * A query, or a Redis command, and its result. Read-only unless Allow Writes is on: the
 * database refuses a change rather than Servera guessing what a statement does. With writes on,
 * the editor wears the change colour and a backup is one click away.
 */
export function QueryView({ serviceId, envId, engine, canEdit }: { serviceId: string; envId: string; engine: 'postgres' | 'redis'; canEdit: boolean }) {
  const histKey = `servera.query.${serviceId}.${envId}`
  const [text, setText] = useState(() => queryHistory(histKey)[0] ?? (engine === 'postgres' ? 'select * from information_schema.tables limit 20' : 'INFO keyspace'))
  const [write, setWrite] = useState(false)
  const [history, setHistory] = useState(() => queryHistory(histKey))
  const area = useRef<HTMLTextAreaElement>(null)
  const started = useRef(0)
  const [took, setTook] = useState<number>()
  const run = useMutation({
    mutationFn: (q: string) => {
      started.current = performance.now()
      return api.dbQuery<DBResultSet & { reply?: unknown; text?: string }>(serviceId, envId, q, write)
    },
    meta: { silent: true },
    onSuccess: (_, q) => {
      setTook(Math.round(performance.now() - started.current))
      remember(histKey, q)
      setHistory(queryHistory(histKey))
    },
  })
  const backup = useMutation({
    mutationFn: () => api.createBackup(serviceId, envId),
    onSuccess: () => toast.success('Backup started: it shows in Backups'),
  })
  const submit = () => {
    if (text.trim()) run.mutate(text)
  }
  useEffect(() => area.current?.focus(), [])

  const r = run.data
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div
        className={cn(
          'overflow-hidden rounded-[14px] bg-surface-2/60 shadow-[inset_0_0_0_1px_var(--border)] transition-shadow',
          write && 'shadow-[inset_0_0_0_1.5px_var(--change)]',
        )}
      >
        <textarea
          ref={area}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
              e.preventDefault()
              submit()
            }
          }}
          spellCheck={false}
          aria-label={engine === 'postgres' ? 'SQL' : 'Command'}
          rows={engine === 'postgres' ? 6 : 2}
          placeholder={engine === 'postgres' ? 'select * from users where email like $$%@example.com$$' : 'HGETALL user:1'}
          className="block w-full resize-y bg-transparent px-4 py-3 font-mono text-[13px] leading-relaxed outline-none"
        />
        <div className="flex items-center gap-3 border-t border-border px-3 py-2">
          {canEdit && (
            <label className="flex items-center gap-2 text-[12.5px]">
              <Switch checked={write} onChange={setWrite} label="Allow writes" />
              <span className={write ? 'font-medium text-change' : 'text-fg-muted'}>{write ? 'Writes allowed' : 'Read-only'}</span>
            </label>
          )}
          {write && (
            <Button size="xs" variant="ghost" icon={<Archive className="size-3" />} loading={backup.isPending} onClick={() => backup.mutate()}>
              Back Up First
            </Button>
          )}
          <div className="ml-auto flex items-center gap-1.5">
            {history.length > 0 && (
              <PopoverRoot>
                <PopoverTrigger asChild>
                  <Button size="sm" variant="ghost" icon={<History className="size-3.5" />}>
                    History
                  </Button>
                </PopoverTrigger>
                <PopoverContent align="end" className="w-96 p-1.5">
                  {history.map((h) => (
                    <button
                      key={h}
                      type="button"
                      onClick={() => setText(h)}
                      className="block w-full truncate rounded-[8px] px-2.5 py-1.5 text-left font-mono text-[12px] text-fg-muted hover:bg-surface-2 hover:text-fg"
                    >
                      {h}
                    </button>
                  ))}
                </PopoverContent>
              </PopoverRoot>
            )}
            <Button size="sm" variant="primary" icon={<Play className="size-3.5" />} loading={run.isPending} onClick={submit} title={`Run (${modKey}↵)`}>
              Run
            </Button>
          </div>
        </div>
      </div>

      {run.isError && <ErrorState message={errorMessage(run.error)} />}
      {r && !run.isPending && (
        <div className="flex min-h-0 flex-1 flex-col gap-2">
          <p className="px-1 text-[12px] text-fg-muted tabular-nums">
            {engine === 'postgres'
              ? r.status
                ? r.status
                : `${count(r.rows?.length ?? 0)} ${r.rows?.length === 1 ? 'row' : 'rows'}`
              : 'Reply'}
            {took !== undefined && ` · ${took} ms`}
            {r.truncated && ' · shortened: the result is larger than the browser takes, add a LIMIT'}
          </p>
          {engine === 'postgres' ? (
            r.columns && r.columns.length > 0 ? (
              <DataGrid className="min-h-0" columns={r.columns.map((name) => ({ name }))} rows={r.rows} cut={r.cut} />
            ) : null
          ) : (
            <pre className="min-h-0 overflow-auto rounded-[14px] bg-surface-2/60 px-4 py-3 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap">
              {r.text ?? JSON.stringify(r.reply, null, 2)}
            </pre>
          )}
        </div>
      )}
    </div>
  )
}
