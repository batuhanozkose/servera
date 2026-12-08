import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Eye, EyeOff, Search, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useIsOwner, useVariables } from '@/lib/queries'
import type { DBExtension } from '@/lib/types'
import { Setting } from '../service/settings/primitives'
import type { ServicePanelContext } from '../service/ServicePanel'

const CREDENTIALS: Record<string, { user?: string; userDefault?: string; password: string; database?: string }> = {
  postgres: { user: 'POSTGRES_USER', password: 'POSTGRES_PASSWORD', database: 'POSTGRES_DB' },
  valkey: { userDefault: 'default', password: 'REDIS_PASSWORD' },
  redis: { userDefault: 'default', password: 'REDIS_PASSWORD' },
  mysql: { userDefault: 'root', password: 'MYSQL_ROOT_PASSWORD', database: 'MYSQL_DATABASE' },
  mongo: { user: 'MONGO_INITDB_ROOT_USERNAME', password: 'MONGO_INITDB_ROOT_PASSWORD' },
}

/** The credentials, from the database's own variables: shown, copied, never guessed. */
export function ConnectionSetting({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const vars = useVariables(service.id, ctx.environment.id)
  const [shown, setShown] = useState(false)
  const spec = CREDENTIALS[service.template ?? '']
  if (!spec) return null
  const value = (k?: string) => vars.data?.variables.find((v) => v.key === k)?.value
  const user = spec.user ? value(spec.user) : spec.userDefault
  const password = value(spec.password)
  const database = value(spec.database)
  const field = (label: string, v: string | undefined, secret = false) => (
    <div className="min-w-0 flex-1">
      <p className="mb-1 text-[12px] text-fg-muted">{label}</p>
      <div className="flex h-9 items-center gap-1 rounded-[10px] bg-surface-2 pr-1 pl-3">
        <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{v === undefined ? '—' : secret && !shown ? '•'.repeat(14) : v}</span>
        {secret && v && (
          <IconButton size="sm" label={shown ? 'Hide the password' : 'Show the password'} onClick={() => setShown((s) => !s)}>
            {shown ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
          </IconButton>
        )}
        {v && <CopyButton value={v} label={`Copy the ${label.toLowerCase()}`} />}
      </div>
    </div>
  )
  return (
    <Setting title="Credentials" description="What apps connect with. Services in this project use them through references." keywords="username password user login">
      <div className="flex flex-wrap gap-3">
        {field('Username', user)}
        {field('Password', password, true)}
        {database !== undefined && field('Database', database)}
      </div>
    </Setting>
  )
}

/**
 * Postgres extensions: the installed ones first, then every one the image ships, searchable.
 * pg_stat_statements is loaded at start; turning it on may need a deploy, which is staged.
 */
export function ExtensionsSetting({ ctx }: { ctx: ServicePanelContext }) {
  const { service, deployment } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const isOwner = useIsOwner()
  const running = deployment?.status === 'active'
  const key = ['service', service.id, envId, 'db', 'extensions']
  const exts = useQuery({ queryKey: key, queryFn: () => api.dbExtensions(service.id, envId), enabled: running })
  const [q, setQ] = useState('')
  const [all, setAll] = useState(false)
  const [remove, setRemove] = useState<DBExtension>()
  const set = useMutation({
    mutationFn: ({ name, install }: { name: string; install: boolean }) => api.dbSetExtension(service.id, envId, name, install),
    meta: { silent: true },
    onSuccess: (r, v) => {
      setRemove(undefined)
      if (r.pendingDeploy) {
        ctx.markPending()
        toast.info(r.message)
      } else toast.success(`${v.name} ${v.install ? 'installed' : 'removed'}`)
      void qc.invalidateQueries({ queryKey: key })
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const list = exts.data ?? []
  const installed = list.filter((e) => e.installed)
  const available = list.filter((e) => !e.installed && (e.name.includes(q.toLowerCase()) || (e.comment ?? '').toLowerCase().includes(q.toLowerCase())))
  const shownAvailable = all || q ? available : available.slice(0, 6)

  const row = (e: DBExtension, action: React.ReactNode) => (
    <li key={e.name} className="flex items-center gap-3 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="flex items-baseline gap-2 text-[13.5px] font-medium">
          {e.name}
          <span className="text-[11.5px] font-normal text-fg-subtle">{e.installed ?? e.version}</span>
        </p>
        {e.comment && <p className="truncate text-[12.5px] text-fg-muted">{e.comment}</p>}
      </div>
      {isOwner && action}
    </li>
  )
  return (
    <Setting title="Extensions" description="Features PostgreSQL adds per database: pgcrypto, uuid-ossp, pg_trgm, and more." keywords="extension install pgcrypto uuid trigram postgis">
      {!running ? (
        <p className="text-[13px] text-fg-muted">Start the database to manage its extensions.</p>
      ) : exts.isError ? (
        <ErrorState message={errorMessage(exts.error)} onRetry={() => void exts.refetch()} />
      ) : exts.isPending ? (
        <SkeletonRows rows={3} />
      ) : (
        <div className="flex flex-col gap-3">
          <ul className="divide-y divide-border overflow-hidden rounded-[14px] bg-surface-2/60">
            {installed.map((e) =>
              row(
                e,
                e.name !== 'plpgsql' && (
                  <Button size="sm" variant="ghost" icon={<Trash2 className="size-3.5" />} onClick={() => setRemove(e)}>
                    Remove
                  </Button>
                ),
              ),
            )}
          </ul>
          <label className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
            <input
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={`Find among ${list.length - installed.length} available`}
              aria-label="Find an extension"
              className="h-9 w-full rounded-[10px] bg-surface-2 pr-3 pl-9 text-[13px] outline-none focus:ring-2 focus:ring-accent/40"
            />
          </label>
          <ul className="divide-y divide-border overflow-hidden rounded-[14px] bg-surface-2/60">
            {shownAvailable.map((e) =>
              row(
                e,
                <Button
                  size="sm"
                  variant="outline"
                  icon={<Download className="size-3.5" />}
                  loading={set.isPending && set.variables?.name === e.name}
                  onClick={() => set.mutate({ name: e.name, install: true })}
                >
                  Install
                </Button>,
              ),
            )}
            {available.length === 0 && <li className="px-4 py-3 text-[13px] text-fg-muted">No extension matches.</li>}
          </ul>
          {!all && !q && available.length > shownAvailable.length && (
            <button type="button" onClick={() => setAll(true)} className="self-start text-[12.5px] text-fg-muted hover:text-fg">
              Show all {available.length}
            </button>
          )}
        </div>
      )}
      <ConfirmDialog
        open={!!remove}
        onOpenChange={(o) => !o && setRemove(undefined)}
        title={`Remove ${remove?.name}?`}
        description="Its functions and types leave the database. PostgreSQL refuses if a table still uses them."
        confirmLabel="Remove"
        danger
        loading={set.isPending}
        onConfirm={() => remove && set.mutate({ name: remove.name, install: false })}
      />
    </Setting>
  )
}
