import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Download, Laptop, ShieldCheck, Smartphone } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { AccountSecurity } from '@/lib/types'

const SECURITY = ['account', 'security'] as const

/** Your account (ADR 0034): two-step sign-in, the password, and where you are signed in. */
export function AccountSection() {
  // One level deeper than other panes: Settings hides a pane's own section heading (the pane title
  // says it), and this pane's three sections keep theirs.
  return (
    <div>
      <div className="flex flex-col gap-10">
        <TwoStepCard />
        <PasswordCard />
        <SessionsCard />
      </div>
    </div>
  )
}

function Heading({ id, title, children }: { id: string; title: string; children?: React.ReactNode }) {
  return (
    <div className="mb-4">
      <h3 id={id} className="text-[16px] font-semibold tracking-tight">
        {title}
      </h3>
      {children && <p className="mt-1 text-[13px] text-fg-muted">{children}</p>}
    </div>
  )
}

// ---- two-step sign-in ----------------------------------------------------------------------------

/** Turns two-step sign-in on or off; also the welcome flow's first step. */
export function TwoStepCard() {
  const qc = useQueryClient()
  const sec = useQuery({ queryKey: SECURITY, queryFn: api.accountSecurity })
  const [codes, setCodes] = useState<string[]>()
  const [confirm, setConfirm] = useState<'disable' | 'codes'>()
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: SECURITY })
    void qc.invalidateQueries({ queryKey: keys.me })
    void qc.invalidateQueries({ queryKey: ['setup', 'checklist'] })
  }

  return (
    <section aria-labelledby="account-two-step">
      <Heading id="account-two-step" title="Two-step sign-in">
        After your password, a code from an authenticator app on your phone (1Password, Google Authenticator, Authy…). A stolen
        password alone no longer opens this installation.
      </Heading>
      {sec.isPending ? (
        <SkeletonRows rows={2} />
      ) : sec.isError ? (
        <ErrorState message={errorMessage(sec.error)} onRetry={() => void sec.refetch()} />
      ) : codes ? (
        <RecoveryCodes codes={codes} onDone={() => setCodes(undefined)} />
      ) : sec.data.twoStep ? (
        <div className="flex items-center gap-3.5 rounded-[14px] bg-surface-2/60 px-4 py-3.5 shadow-[inset_0_0_0_1px_var(--border)]">
          <ShieldCheck className="size-5 shrink-0 text-success" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="text-[14px] font-medium">On {sec.data.enabledAt && <span className="font-normal text-fg-muted">since {relativeTime(sec.data.enabledAt)}</span>}</p>
            <p className={cn('mt-0.5 text-[12.5px]', sec.data.recoveryCodesLeft <= 3 ? 'text-warning' : 'text-fg-muted')}>
              {sec.data.recoveryCodesLeft} of 10 recovery codes left
              {sec.data.recoveryCodesLeft <= 3 && ': make new ones before they run out'}
            </p>
          </div>
          <Button size="sm" variant="outline" className="bg-transparent" onClick={() => setConfirm('codes')}>
            New Recovery Codes
          </Button>
          <Button size="sm" variant="outline" className="bg-transparent" onClick={() => setConfirm('disable')}>
            Turn Off
          </Button>
        </div>
      ) : (
        <SetUp
          onEnabled={(c) => {
            setCodes(c)
            refresh()
          }}
        />
      )}
      <ConfirmIdentity
        open={confirm !== undefined}
        mode={confirm}
        onClose={() => setConfirm(undefined)}
        onDone={(c) => {
          setConfirm(undefined)
          if (c) setCodes(c)
          else toast.success('Two-step sign-in is off. Your other sessions were signed out.')
          refresh()
        }}
      />
    </section>
  )
}

function SetUp({ onEnabled }: { onEnabled: (codes: string[]) => void }) {
  const setup = useMutation({ mutationFn: api.twoStepSetup, meta: { silent: true } })
  const [code, setCode] = useState('')
  const enable = useMutation({
    mutationFn: () => api.twoStepEnable(code),
    meta: { silent: true },
    onSuccess: (r) => onEnabled(r.recoveryCodes),
  })
  const s = setup.data
  if (!s) {
    return (
      <div className="flex items-center gap-3.5 rounded-[14px] bg-surface-2/60 px-4 py-3.5 shadow-[inset_0_0_0_1px_var(--border)]">
        <Smartphone className="size-5 shrink-0 text-fg-subtle" aria-hidden />
        <p className="min-w-0 flex-1 text-[14px] text-fg-muted">Off: a password is enough to sign in.</p>
        <Button size="sm" variant="primary" loading={setup.isPending} onClick={() => setup.mutate()}>
          Set Up
        </Button>
        {setup.error && <p className="text-[12.5px] text-danger">{errorMessage(setup.error)}</p>}
      </div>
    )
  }
  return (
    <div className="flex gap-6 rounded-[18px] bg-surface-2/60 p-5 shadow-[inset_0_0_0_1px_var(--border)]">
      {/* The code is drawn on this server: the secret never goes to a QR service. */}
      <div className="size-[168px] shrink-0 overflow-hidden rounded-[12px] bg-white p-1.5" role="img" aria-label="QR code for your authenticator app" dangerouslySetInnerHTML={{ __html: s.qr }} />
      <form
        className="flex min-w-0 flex-1 flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (code.trim()) enable.mutate()
        }}
      >
        <ol className="flex flex-col gap-1.5 text-[13px] text-fg-muted">
          <li>
            <span className="font-medium text-fg">1.</span> Scan the code with your authenticator app.
          </li>
          <li>
            <span className="font-medium text-fg">2.</span> Enter the six-digit code it shows.
          </li>
        </ol>
        <details className="text-[12.5px] text-fg-muted">
          <summary className="cursor-pointer hover:text-fg">Cannot scan? Enter the key instead</summary>
          <div className="mt-2 flex items-center gap-1.5">
            <code className="rounded-[8px] bg-surface-3 px-2 py-1 font-mono text-[12.5px] tracking-wider text-fg">{s.secret.match(/.{1,4}/g)?.join(' ')}</code>
            <CopyButton value={s.secret} label="Copy the key" />
          </div>
          <p className="mt-1">Account: {s.account} · time-based, 6 digits</p>
        </details>
        <div className="mt-auto flex items-end gap-2">
          <Field label="Code" htmlFor="two-step-code" className="w-40">
            <Input
              id="two-step-code"
              inputMode="numeric"
              autoComplete="one-time-code"
              autoFocus
              placeholder="123 456"
              maxLength={7}
              className="font-mono tracking-widest"
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/[^\d ]/g, ''))}
            />
          </Field>
          <Button type="submit" variant="primary" className="h-9" loading={enable.isPending} disabled={code.replace(/\s/g, '').length !== 6}>
            Turn On
          </Button>
        </div>
        {enable.error && <p className="text-[12.5px] text-danger">{errorMessage(enable.error)}</p>}
      </form>
    </div>
  )
}

/** Recovery codes, shown once: each opens the account once when the phone is not at hand. */
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const [copied, setCopied] = useState(false)
  const text = `Servera recovery codes (${window.location.host})\nEach works once, instead of a code from your authenticator app.\n\n${codes.join('\n')}\n`
  return (
    <div className="rounded-[18px] bg-surface-2/60 p-5 shadow-[inset_0_0_0_1.5px_var(--change)]">
      <p className="text-[14px] font-medium">Save your recovery codes</p>
      <p className="mt-1 text-[13px] text-fg-muted">
        If you lose your phone, each code signs you in once. They are shown only now: keep them in a password manager or on
        paper, not on this server.
      </p>
      <ul className="mt-4 grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-[12px] bg-surface px-5 py-4 font-mono text-[14px] tracking-wide sm:grid-cols-2">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="mt-4 flex items-center gap-2">
        <Button
          size="sm"
          variant="outline"
          className="bg-transparent"
          icon={copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
          onClick={() => {
            void navigator.clipboard.writeText(text)
            setCopied(true)
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="bg-transparent"
          icon={<Download className="size-3.5" />}
          onClick={() => {
            const a = document.createElement('a')
            a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
            a.download = `servera-recovery-codes-${window.location.hostname}.txt`
            a.click()
            URL.revokeObjectURL(a.href)
          }}
        >
          Download
        </Button>
        <Button size="sm" variant="primary" className="ml-auto" onClick={onDone}>
          I Saved Them
        </Button>
      </div>
    </div>
  )
}

/** Turning two-step sign-in off, or new recovery codes: the password and a current code. */
function ConfirmIdentity({
  open,
  mode,
  onClose,
  onDone,
}: {
  open: boolean
  mode?: 'disable' | 'codes'
  onClose: () => void
  onDone: (codes?: string[]) => void
}) {
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const run = useMutation({
    mutationFn: async () => {
      if (mode === 'codes') return (await api.twoStepRecoveryCodes({ password, code })).recoveryCodes
      await api.twoStepDisable({ password, code })
      return undefined
    },
    meta: { silent: true },
    onSuccess: (c) => {
      setPassword('')
      setCode('')
      onDone(c)
    },
  })
  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o) {
          run.reset()
          onClose()
        }
      }}
    >
      <DialogContent
        title={mode === 'codes' ? 'New recovery codes' : 'Turn off two-step sign-in?'}
        description={
          mode === 'codes'
            ? 'The codes you have now stop working, and ten new ones are shown once.'
            : 'A password alone will sign in again, and your other sessions are signed out.'
        }
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            run.mutate()
          }}
        >
          <Field label="Password" htmlFor="confirm-password">
            <Input id="confirm-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </Field>
          <Field label="Code from your app, or a recovery code" htmlFor="confirm-code">
            <Input id="confirm-code" autoComplete="one-time-code" className="font-mono" value={code} onChange={(e) => setCode(e.target.value)} />
          </Field>
          {run.error && <ErrorState message={errorMessage(run.error)} />}
          <DialogFooter>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" variant={mode === 'codes' ? 'primary' : 'danger'} loading={run.isPending} disabled={!password || !code.trim()}>
              {mode === 'codes' ? 'Make New Codes' : 'Turn Off'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

// ---- password ----------------------------------------------------------------------------------------

function PasswordCard() {
  const qc = useQueryClient()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [again, setAgain] = useState('')
  const mismatch = again.length > 0 && again !== next
  const short = next.length > 0 && next.length < 12
  const change = useMutation({
    mutationFn: () => api.changePassword({ current, new: next }),
    meta: { silent: true },
    onSuccess: () => {
      setCurrent('')
      setNext('')
      setAgain('')
      toast.success('Password changed. Your other sessions were signed out.')
      void qc.invalidateQueries({ queryKey: SECURITY })
    },
  })
  return (
    <section aria-labelledby="account-password">
      <Heading id="account-password" title="Password">
        At least 12 characters. Changing it signs you out everywhere but here.
      </Heading>
      <form
        className="grid max-w-[640px] grid-cols-3 items-start gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          change.mutate()
        }}
      >
        {/* For password managers: the account this password belongs to. */}
        <input type="text" name="username" autoComplete="username" value={qc.getQueryData<{ user: { email: string } }>(keys.me)?.user.email ?? ''} readOnly hidden />
        <Field label="Current password" htmlFor="pw-current">
          <Input id="pw-current" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
        </Field>
        <Field label="New password" htmlFor="pw-new" error={short ? 'At least 12 characters' : undefined}>
          <Input id="pw-new" type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
        </Field>
        <Field label="New password again" htmlFor="pw-again" error={mismatch ? 'Not the same' : undefined}>
          <Input id="pw-again" type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </Field>
        <div className="col-span-3 flex items-center gap-3">
          <Button type="submit" variant="secondary" loading={change.isPending} disabled={!current || next.length < 12 || next !== again}>
            Change Password
          </Button>
          {change.error && <p className="text-[12.5px] text-danger">{errorMessage(change.error)}</p>}
        </div>
      </form>
    </section>
  )
}

// ---- sessions ------------------------------------------------------------------------------------------

/** "Chrome on macOS" from a user agent; the raw string is the title. */
function deviceName(ua: string): string {
  if (!ua) return 'Unknown browser'
  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /Firefox\//.test(ua)
      ? 'Firefox'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Safari\//.test(ua)
          ? 'Safari'
          : /curl\//.test(ua)
            ? 'curl'
            : 'A browser'
  const os = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Mac OS X|Macintosh/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  return os ? `${browser} on ${os}` : browser
}

function SessionsCard() {
  const qc = useQueryClient()
  const sec = useQuery({ queryKey: SECURITY, queryFn: api.accountSecurity })
  const [confirmOthers, setConfirmOthers] = useState(false)
  const end = useMutation({
    mutationFn: api.endSession,
    meta: { silent: true },
    onSuccess: (_r, id) => {
      toast.success(id === 'others' ? 'Signed out everywhere else' : 'Session signed out')
      setConfirmOthers(false)
      void qc.invalidateQueries({ queryKey: SECURITY })
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  const list = (sec.data as AccountSecurity | undefined)?.sessions ?? []
  const others = list.filter((s) => !s.current).length
  return (
    <section aria-labelledby="account-sessions">
      <div className="mb-4 flex items-end gap-3">
        <div className="min-w-0 flex-1">
          <h3 id="account-sessions" className="text-[16px] font-semibold tracking-tight">
            Where you are signed in
          </h3>
          <p className="mt-1 text-[13px] text-fg-muted">Browsers signed in to this installation. CLI sign-ins are API tokens, under API Tokens.</p>
        </div>
        {others > 0 && (
          <Button size="sm" variant="outline" className="bg-transparent" onClick={() => setConfirmOthers(true)}>
            Sign Out Everywhere Else
          </Button>
        )}
      </div>
      {sec.isPending ? (
        <SkeletonRows rows={2} />
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-[14px] bg-surface-2/60 shadow-[inset_0_0_0_1px_var(--border)]">
          {list.map((s) => (
            <li key={s.id} className="flex items-center gap-3.5 py-3 pr-3 pl-4">
              <Laptop className="size-[18px] shrink-0 text-fg-muted" aria-hidden />
              <div className="min-w-0 flex-1">
                <p className="truncate text-[14px]" title={s.userAgent}>
                  {deviceName(s.userAgent)}
                  {s.current && <span className="ml-2 text-[12px] font-medium text-success">This browser</span>}
                </p>
                <p className="mt-0.5 text-[12.5px] text-fg-muted">
                  {s.ip || 'unknown address'} · {s.current ? 'active now' : `last active ${relativeTime(s.lastSeenAt)}`} · signed in {relativeTime(s.createdAt)}
                </p>
              </div>
              {!s.current && (
                <Button size="sm" variant="ghost" loading={end.isPending && end.variables === s.id} onClick={() => end.mutate(s.id)}>
                  Sign Out
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {others === 0 && list.length > 0 && (
        <p className="mt-2 px-1 text-[12.5px] text-fg-subtle">Only this browser is signed in.</p>
      )}
      <ConfirmDialog
        open={confirmOthers}
        onOpenChange={setConfirmOthers}
        title="Sign out everywhere else?"
        description={`${others} other ${others === 1 ? 'session ends' : 'sessions end'}; this browser stays signed in. API tokens keep working.`}
        confirmLabel="Sign Out"
        loading={end.isPending}
        onConfirm={() => end.mutate('others')}
      />
    </section>
  )
}
