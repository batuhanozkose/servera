import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle, CircleCheck, CircleX, Loader2, Server, TriangleAlert, Undo2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { UpgradeInfo, VersionInfo } from '@/lib/types'

const card = 'rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]'
const upgradeKey = ['system', 'upgrade'] as const

/**
 * One-click upgrades (ADR 0022). The button starts the upgrader on the server, which backs up,
 * switches and checks Servera, and goes back on its own if the new version does not start. The
 * dashboard loses its connection while Servera restarts and picks up the result when it is back:
 * every started upgrade ends on "Now on vX" or "Went back to vY", with the log.
 */
export function UpgradePanel({ v }: { v: VersionInfo }) {
  const qc = useQueryClient()
  const [started, setStarted] = useState(false)
  const [confirm, setConfirm] = useState<'upgrade' | 'nodes' | null>(null)
  const [password, setPassword] = useState('')
  const info = useQuery({
    queryKey: upgradeKey,
    queryFn: api.upgradeInfo,
    // While an upgrade runs, ask often; Servera restarting answers with errors, which are retried.
    refetchInterval: (q) => {
      const d = q.state.data
      const done = d?.status && d.status.state !== 'running' && d.status.version === v.latest?.version
      return (started && !done) || d?.status?.state === 'running' || d?.nodesRunning ? 2000 : false
    },
    retry: started ? true : 1,
    retryDelay: 2000,
  })
  const d = info.data
  const state = d?.status?.state
  const finished = started && state !== undefined && state !== 'running' && d?.status?.version === v.latest?.version
  const waiting = started && !finished
  // Back from the restart: the version shown above is the new one.
  useEffect(() => {
    if (finished) void qc.invalidateQueries({ queryKey: keys.version })
  }, [finished, qc])

  const start = useMutation({
    mutationFn: () => api.startUpgrade(v.latest!.version, password),
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(null)
      setPassword('')
      setStarted(true)
      void qc.invalidateQueries({ queryKey: upgradeKey })
    },
  })
  const nodes = useMutation({
    mutationFn: () => api.upgradeNodes(password),
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(null)
      setPassword('')
      void qc.invalidateQueries({ queryKey: upgradeKey })
    },
  })

  const running = state === 'running' && !d?.stale
  const restarting = waiting && (info.isError || info.isRefetchError)
  const behind = (d?.nodes ?? []).filter((n) => !n.controlPlane && n.version.replace(/^v/, '') !== v.current.replace(/^v/, ''))
  // Shown for a day after it ended (measured from when the answer came, not from each render).
  const recent = d?.status && info.dataUpdatedAt - new Date(d.status.updatedAt).getTime() < 24 * 3600 * 1000

  return (
    <>
      {(running || restarting) && d?.status ? (
        <Progress info={d} restarting={restarting} />
      ) : d?.status && recent && state !== 'running' ? (
        <Outcome info={d} current={v.current} />
      ) : d?.status && d.stale ? (
        <Outcome info={d} current={v.current} />
      ) : null}

      {v.updateAvailable && v.latest && !running && !restarting && (
        <div className={cn(card, 'flex items-center gap-4')}>
          <div className="min-w-0 flex-1">
            <h3 className="text-[14px] font-semibold">Upgrade to {v.latest.version}</h3>
            <p className="mt-0.5 text-[13px] leading-snug text-fg-muted">
              {d?.available
                ? `Servera backs up its database, switches to ${v.latest.version} and checks it starts; if it does not, it goes back to ${v.current} on its own. Your apps keep running. The dashboard reconnects after about a minute.`
                : (d?.reason ?? 'Checking whether this server can upgrade itself…')}
            </p>
            {d?.available && d.runningDeploys > 0 && (
              <p className="mt-1.5 flex items-center gap-1.5 text-[12.5px] text-warning">
                <TriangleAlert className="size-3.5" />
                {d.runningDeploys === 1 ? 'A deploy is running' : `${d.runningDeploys} deploys are running`}: upgrading now restarts it. Wait
                for it to finish if you can.
              </p>
            )}
          </div>
          {d?.available && (
            <Button variant="primary" icon={<ArrowUpCircle className="size-4" />} onClick={() => setConfirm('upgrade')}>
              Upgrade
            </Button>
          )}
        </div>
      )}

      {!v.updateAvailable && !running && behind.length > 0 && (
        <div className={cn(card, 'flex flex-col gap-3')}>
          <div className="flex items-center gap-4">
            <div className="min-w-0 flex-1">
              <h3 className="text-[14px] font-semibold">
                {behind.length === 1 ? 'A server runs an older agent' : `${behind.length} servers run an older agent`}
              </h3>
              <p className="mt-0.5 text-[13px] leading-snug text-fg-muted">
                Upgrade them to {v.current}, one at a time. Each goes back on its own if its new agent does not connect, and the rest wait.
              </p>
            </div>
            {d?.nodesRunning ? (
              <span className="flex items-center gap-1.5 text-[13px] text-fg-muted">
                <Loader2 className="size-3.5 animate-spin" /> Upgrading {d.nodesCurrent}…
              </span>
            ) : (
              /^v?\d+\.\d+\.\d+/.test(v.current) && (
                <Button icon={<Server className="size-4" />} onClick={() => setConfirm('nodes')}>
                  Upgrade Servers
                </Button>
              )
            )}
          </div>
          <ul className="divide-y divide-border rounded-[12px] bg-surface-2/60 text-[13px]">
            {behind.map((n) => {
              const done = d?.nodesDone.find((o) => o.node === n.name)
              return (
                <li key={n.name} className="flex items-center gap-3 px-4 py-2.5">
                  <span className="min-w-0 flex-1 truncate font-medium">{n.name}</span>
                  <span className="font-mono text-[12px] text-fg-muted">{n.version || 'unknown'}</span>
                  {done && !done.ok && <span className="text-[12.5px] text-danger">{done.detail}</span>}
                  {!n.online && <span className="text-[12.5px] text-fg-muted">offline</span>}
                </li>
              )
            })}
          </ul>
        </div>
      )}

      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(o) => {
          if (!o) {
            setConfirm(null)
            setPassword('')
            start.reset()
            nodes.reset()
          }
        }}
        icon={confirm === 'nodes' ? <Server className="size-5" /> : <ArrowUpCircle className="size-5" />}
        title={confirm === 'nodes' ? `Upgrade the servers to ${v.current}?` : `Upgrade Servera to ${v.latest?.version}?`}
        description={
          confirm === 'nodes'
            ? 'Each server restarts its agent on the new version; its apps keep running. Confirm with your password.'
            : 'Read the release notes below for anything to do first. Confirm with your password.'
        }
        confirmLabel={confirm === 'nodes' ? 'Upgrade Servers' : 'Upgrade'}
        loading={start.isPending || nodes.isPending}
        onConfirm={() => (confirm === 'nodes' ? nodes.mutate() : start.mutate())}
      >
        <Input
          type="password"
          autoComplete="current-password"
          aria-label="Your password"
          placeholder="Your password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          className="h-10"
        />
        {(start.error || nodes.error) && <p className="mt-2 text-center text-[12.5px] text-danger">{errorMessage(start.error ?? nodes.error)}</p>}
      </ConfirmDialog>
    </>
  )
}

/** A running upgrade: its step, and the connection lost while Servera restarts. */
function Progress({ info, restarting }: { info: UpgradeInfo; restarting: boolean }) {
  const st = info.status!
  return (
    <div className={cn(card, 'flex flex-col gap-3')} aria-live="polite">
      <div className="flex items-start gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-[12px] bg-change/15 text-change">
          <Loader2 className="size-4 animate-spin" />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[14px] font-semibold">Upgrading to {st.version}</h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            {restarting ? 'Servera is restarting on the new version; this page reconnects on its own.' : st.step}
          </p>
          {st.detail && <p className="mt-1 text-[12.5px] text-warning">{st.detail}</p>}
          <p className="mt-1 text-[12px] text-fg-muted">Started {relativeTime(st.startedAt)}. You can leave this page; the upgrade goes on.</p>
        </div>
      </div>
      <Log text={st.log} />
    </div>
  )
}

/** How the last upgrade ended. */
function Outcome({ info, current }: { info: UpgradeInfo; current: string }) {
  const st = info.status!
  const failed = info.stale || st.state === 'failed'
  const back = st.state === 'rolled-back'
  return (
    <div className={cn(card, 'flex flex-col gap-3')} role={failed || back ? 'alert' : undefined}>
      <div className="flex items-start gap-3">
        <span
          className={cn(
            'flex size-9 shrink-0 items-center justify-center rounded-[12px]',
            failed ? 'bg-danger-soft text-danger' : back ? 'bg-warning-soft text-warning' : 'bg-success-soft text-success',
          )}
        >
          {failed ? <CircleX className="size-4" /> : back ? <Undo2 className="size-4" /> : <CircleCheck className="size-4" />}
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[14px] font-semibold">
            {failed
              ? `The upgrade to ${st.version} did not finish`
              : back
                ? `The upgrade to ${st.version} failed; Servera went back to ${st.from || current}`
                : `Now on ${st.version}`}
          </h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            {info.stale
              ? 'It stopped reporting progress. Check the server, and the log below.'
              : failed || back
                ? st.detail || 'See the log below.'
                : `Upgraded ${relativeTime(st.updatedAt)}; the database backup taken first is kept on the server.`}
          </p>
        </div>
      </div>
      {(failed || back) && <Log text={st.log} open />}
    </div>
  )
}

function Log({ text, open }: { text: string; open?: boolean }) {
  if (!text.trim()) return null
  return (
    <details open={open} className="rounded-[12px] bg-surface-2/60 px-4 py-2.5">
      <summary className="cursor-pointer text-[12.5px] font-medium text-fg-muted">Log</summary>
      <pre className="mt-2 max-h-[280px] overflow-auto font-mono text-[11.5px] leading-relaxed whitespace-pre-wrap text-fg-muted">{text}</pre>
    </details>
  )
}
