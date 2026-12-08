import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cloud, ExternalLink, Globe, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'

const cloudflareKey = keys.cloudflare
// Every service's domain list (keys.domains): zones decide which show Set Up with Cloudflare.
const isDomainsQuery = (q: { queryKey: readonly unknown[] }) => q.queryKey[0] === 'service' && q.queryKey[3] === 'domains'
const card = 'rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]'

/**
 * The Cloudflare API token that lets Servera set up custom domains (ADR 0023): its zones when
 * connected, how to create one when not.
 */
export function CloudflareSection() {
  const qc = useQueryClient()
  const status = useQuery({ queryKey: cloudflareKey, queryFn: api.cloudflare })
  const [token, setToken] = useState('')
  const [replacing, setReplacing] = useState(false)
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const [saved, flashSaved] = useFlash()
  const save = useMutation({
    mutationFn: () => api.saveCloudflare(token),
    meta: { silent: true },
    onSuccess: (st) => {
      qc.setQueryData(cloudflareKey, st)
      void qc.invalidateQueries({ predicate: isDomainsQuery })
      setToken('')
      setReplacing(false)
      flashSaved()
    },
  })
  const disconnect = useMutation({
    mutationFn: api.disconnectCloudflare,
    onSuccess: () => {
      setConfirmDisconnect(false)
      void qc.invalidateQueries({ queryKey: cloudflareKey })
      void qc.invalidateQueries({ predicate: isDomainsQuery })
    },
  })

  if (status.isPending) return <SkeletonRows rows={3} />
  if (status.error) return <ErrorState message={errorMessage(status.error)} />
  const st = status.data
  const showForm = !st.connected || replacing

  return (
    <section className="flex flex-col gap-5">
      <div className="sr-only">Cloudflare</div>
      <div className={card}>
        <div className="flex items-start gap-3">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-[12px] bg-surface-2 text-fg-muted">
            <Cloud className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <h3 className="text-[14px] font-semibold">{st.connected ? 'Connected' : 'Set up domains in one step'}</h3>
            <p className="mt-0.5 text-[13px] text-fg-muted">
              {st.connected
                ? 'Custom domains in these zones show Set Up with Cloudflare: Servera shows the change, you confirm, and it can be moved back.'
                : 'With a Cloudflare API token, Servera creates the DNS records for custom domains on Cloudflare after you confirm the change, and can put the old records back.'}
            </p>
          </div>
          {st.connected && !replacing && (
            <span className="flex shrink-0 gap-2">
              <Button size="sm" icon={<KeyRound className="size-3.5" />} onClick={() => setReplacing(true)}>
                Replace Token
              </Button>
              <Button size="sm" variant="destructive" onClick={() => setConfirmDisconnect(true)}>
                Disconnect
              </Button>
            </span>
          )}
        </div>

        {st.connected && (
          <div className="mt-4 border-t border-border pt-4">
            {st.error ? (
              <p className="text-[13px] text-warning">Cloudflare did not answer: {st.error}</p>
            ) : (
              <>
                <p className="mb-2 text-[12px] font-medium text-fg-subtle">
                  {st.zones.length === 1 ? 'Can edit DNS of 1 domain' : `Can edit DNS of ${st.zones.length} domains`}
                </p>
                <ul className="flex flex-wrap gap-1.5">
                  {st.zones.map((z) => (
                    <li
                      key={z}
                      className="inline-flex h-7 items-center gap-1.5 rounded-[8px] bg-surface-3/70 px-2.5 font-mono text-[12.5px]"
                    >
                      <Globe className="size-3 text-fg-subtle" />
                      {z}
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
        )}
      </div>

      {showForm && (
        <div className={card}>
          <h3 className="text-[14px] font-semibold">{replacing ? 'Replace the token' : 'Connect Cloudflare'}</h3>
          <ol className="mt-2 flex list-decimal flex-col gap-1 pl-5 text-[13px] text-fg-muted marker:text-fg-subtle">
            <li>
              In Cloudflare, open{' '}
              <a
                href="https://dash.cloudflare.com/profile/api-tokens"
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-0.5 text-fg underline underline-offset-2"
              >
                My Profile → API Tokens
                <ExternalLink className="size-3" />
              </a>{' '}
              and choose <span className="font-medium text-fg">Create Token</span> → Create Custom Token.
            </li>
            <li>
              Permissions: <span className="font-medium text-fg">Zone → Zone → Read</span> and{' '}
              <span className="font-medium text-fg">Zone → DNS → Edit</span>.
            </li>
            <li>Zone Resources: only the domains you serve from Servera.</li>
            <li>Create it and paste it here. Servera stores it encrypted and never shows it again.</li>
          </ol>
          <form
            className="mt-4 flex items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate()
            }}
          >
            <Field label="API token" htmlFor="cf-token" className="flex-1">
              <Input
                id="cf-token"
                type="password"
                autoComplete="off"
                spellCheck={false}
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder="Paste the token"
                className="font-mono"
              />
            </Field>
            {replacing && (
              <Button
                type="button"
                onClick={() => {
                  setReplacing(false)
                  setToken('')
                  save.reset()
                }}
              >
                Cancel
              </Button>
            )}
            <DoneButton
              type="submit"
              variant="primary"
              done={saved}
              doneLabel="Connected"
              loading={save.isPending}
              disabled={!token.trim()}
            >
              Connect
            </DoneButton>
          </form>
          {save.error && (
            <p className="mt-2 text-[12.5px] text-danger" role="alert">
              {errorMessage(save.error)}
            </p>
          )}
        </div>
      )}

      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect Cloudflare?"
        description="Servera forgets the token. Records it already set up stay in Cloudflare and keep working; Move Back needs the token, so connect again before moving a domain back. Delete the token in Cloudflare too if you no longer need it."
        confirmLabel="Disconnect"
        danger
        loading={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </section>
  )
}
