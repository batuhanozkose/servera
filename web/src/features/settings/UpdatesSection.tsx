import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle, CircleCheck, CircleDashed, ExternalLink, RefreshCw } from 'lucide-react'
import { CodeBlock } from '@/components/ui/CopyField'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Markdown } from '@/components/ui/Markdown'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { useFlash } from '@/lib/motion'
import { UpgradePanel } from './UpgradePanel'
import { keys, useNodes, versionQuery } from '@/lib/queries'

const card = 'rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]'

/**
 * The installed version, the newest release with its notes, the Upgrade button (ADR 0022) and the
 * command that does the same from the server (ADR 0021).
 */
export function UpdatesSection() {
  const qc = useQueryClient()
  const info = useQuery(versionQuery)
  const nodes = useNodes(false)
  const [checked, flashChecked] = useFlash()
  const check = useMutation({
    mutationFn: api.checkVersion,
    meta: { silent: true },
    onSuccess: (fresh) => {
      qc.setQueryData(keys.version, fresh)
      flashChecked()
    },
  })

  if (info.isPending) return <SkeletonRows rows={3} />
  if (info.error) return <ErrorState message={errorMessage(info.error)} />
  const v = info.data
  const latest = v.latest
  const others = (nodes.data?.length ?? 1) - 1

  let status: string
  if (!v.checkEnabled) {
    status = /^v?\d+\.\d+\.\d+/.test(v.current)
      ? 'Update checks are off for this installation (SERVERA_UPDATE_CHECK=off).'
      : 'A development build: there is no release to compare it with.'
  } else if (v.updateAvailable && latest) {
    status = `Servera ${latest.version} is available, released ${new Date(latest.publishedAt).toLocaleDateString(undefined, { dateStyle: 'medium' })}.`
  } else if (v.checkedAt) {
    status = `Up to date. Checked ${relativeTime(v.checkedAt)}.`
  } else {
    status = 'Not checked yet: the first check runs a minute after the server starts.'
  }

  return (
    <div className="flex flex-col gap-5">
      <div className={card}>
        <div className="flex items-start gap-3">
          <span
            className={cn(
              'flex size-9 shrink-0 items-center justify-center rounded-[12px]',
              v.updateAvailable ? 'bg-change/15 text-change' : 'bg-surface-2 text-fg-muted',
            )}
          >
            {v.updateAvailable ? (
              <ArrowUpCircle className="size-4" />
            ) : v.checkEnabled && v.checkedAt && !v.checkError ? (
              <CircleCheck className="size-4" />
            ) : (
              <CircleDashed className="size-4" />
            )}
          </span>
          <div className="min-w-0 flex-1">
            <h3 className="text-[14px] font-semibold">
              Servera <span className="font-mono text-[13px]">{v.current}</span>
            </h3>
            <p className="mt-0.5 text-[13px] text-fg-muted">{status}</p>
            {(check.error || v.checkError) && (
              <p className="mt-1 text-[12.5px] text-warning">
                The last check failed: {check.error ? errorMessage(check.error) : v.checkError}
              </p>
            )}
          </div>
          {v.checkEnabled && (
            <DoneButton
              size="sm"
              icon={<RefreshCw className={cn('size-3.5', check.isPending && 'animate-spin')} />}
              done={checked}
              doneLabel="Checked"
              disabled={check.isPending}
              onClick={() => check.mutate()}
            >
              {check.isPending ? 'Checking…' : 'Check Now'}
            </DoneButton>
          )}
        </div>
      </div>

      <UpgradePanel v={v} />

      {v.updateAvailable && latest && v.command && (
        <>
          <div className={cn(card, 'flex flex-col gap-4')}>
            <div className="flex items-center justify-between gap-3">
              <h3 className="text-[14px] font-semibold">What&apos;s new in {latest.version}</h3>
              <a
                href={latest.url}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 text-[12.5px] font-medium text-fg-muted hover:text-fg"
              >
                Release page
                <ExternalLink className="size-3" />
              </a>
            </div>
            <div className="max-h-[360px] overflow-y-auto pr-1">
              {latest.notes.trim() ? <Markdown text={latest.notes} /> : <p className="text-[13px] text-fg-muted">No notes for this release.</p>}
            </div>
          </div>

          <div className={cn(card, 'flex flex-col gap-4')}>
            <div>
              <h3 className="text-[14px] font-semibold">Or from the server&apos;s terminal</h3>
              <p className="mt-0.5 text-[13px] text-fg-muted">
                The same upgrade the button runs. Run this on the server that runs Servera&apos;s control plane. It backs up
                Servera&apos;s database first, keeps your apps running, and goes back to {v.current} on its own if the new
                version does not start.
              </p>
            </div>
            <CodeBlock title="Control-plane server" code={v.command} />
            {others > 0 && (
              <CodeBlock
                title={others === 1 ? 'Then on the other server' : `Then on each of the other ${others} servers`}
                code={`sudo /opt/servera/upgrade.sh --agent-only --version ${latest.version}`}
              />
            )}
          </div>
        </>
      )}
    </div>
  )
}
