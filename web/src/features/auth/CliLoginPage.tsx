import { useMutation, useQuery } from '@tanstack/react-query'
import { CheckCircle2, Terminal, XCircle } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { AuthLayout } from './AuthLayout'

/**
 * Confirms a `servera login` device code and issues an API token to that CLI. The code is always
 * typed by the person from their own terminal, never taken from the link: otherwise anyone could
 * send a link with their own code and get their CLI approved by whoever clicks it.
 */
export function CliLoginPage() {
  const [typed, setTyped] = useState('')
  const [code, setCode] = useState('')

  const info = useQuery({
    queryKey: ['cli-login', code],
    queryFn: () => api.cliLoginInfo(code),
    enabled: code !== '',
    retry: false,
    meta: { silent: true },
  })
  const decide = useMutation({
    mutationFn: (approve: boolean) => api.cliLoginApprove({ userCode: code, approve }),
    meta: { silent: true },
  })

  if (!code) {
    return (
      <AuthLayout title="Connect the CLI" subtitle="Enter the code shown by `servera login`.">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            setCode(typed.trim().toUpperCase())
          }}
        >
          <Field label="Code" htmlFor="code">
            <Input
              id="code"
              autoFocus
              required
              placeholder="ABCD-EFGH"
              className="font-mono uppercase tracking-widest"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
            />
          </Field>
          <Button type="submit" variant="primary" className="w-full">
            Continue
          </Button>
        </form>
      </AuthLayout>
    )
  }

  if (decide.isSuccess) {
    const approved = decide.variables
    return (
      <AuthLayout
        title={approved ? 'CLI connected' : 'Request denied'}
        subtitle={approved ? 'You can close this tab and return to your terminal.' : 'The CLI was not given access.'}
      >
        <div className="flex items-center justify-center py-2">
          {approved ? <CheckCircle2 className="size-10 text-success" /> : <XCircle className="size-10 text-danger" />}
        </div>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout title="Authorize the Servera CLI" subtitle="A terminal is asking to act on your behalf.">
      {info.isPending ? (
        <p className="text-center text-[13px] text-fg-muted">Checking the code…</p>
      ) : info.error ? (
        <div className="flex flex-col gap-3">
          <ErrorState message={errorMessage(info.error)} />
          <Button className="w-full" onClick={() => setCode('')}>
            Enter another code
          </Button>
        </div>
      ) : info.data.approved ? (
        <p className="text-center text-[13px] text-fg-muted">This code was already approved.</p>
      ) : (
        <div className="flex flex-col gap-5">
          <div className="flex items-start gap-3 rounded-lg border border-border bg-bg p-3">
            <Terminal className="mt-0.5 size-4 shrink-0 text-fg-muted" />
            <div className="min-w-0 text-[13px]">
              <div className="font-medium">{info.data.client || 'servera CLI'}</div>
              <div className="text-fg-muted">
                Code <span className="font-mono tracking-widest text-fg">{info.data.userCode}</span>
              </div>
              <div className="text-fg-muted">
                Requested {relativeTime(info.data.createdAt)} from{' '}
                <span className="font-mono text-fg">{info.data.ip || 'unknown address'}</span>
                {info.data.requestedFromHere ? ' (this network)' : ''}
              </div>
            </div>
          </div>
          <p className="text-[13px] text-fg-muted">
            Only approve if you just ran <span className="font-mono">servera login</span> yourself and this code is
            shown in your terminal. If someone sent you this code, deny it. The CLI gets an API token with your
            permissions; you can revoke it later.
          </p>
          {decide.error && <ErrorState message={errorMessage(decide.error)} />}
          <div className="flex gap-2">
            <Button className="flex-1" onClick={() => decide.mutate(false)} disabled={decide.isPending}>
              Deny
            </Button>
            <Button
              variant="primary"
              className="flex-1"
              onClick={() => decide.mutate(true)}
              loading={decide.isPending && decide.variables}
            >
              Authorize
            </Button>
          </div>
        </div>
      )}
    </AuthLayout>
  )
}
