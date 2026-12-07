import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import { AuthLayout } from './AuthLayout'

const MIN_PASSWORD = 12

export function SetupPage() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [touched, setTouched] = useState(false)
  const setup = useMutation({
    mutationFn: api.setup,
    meta: { silent: true },
    onSuccess: async () => {
      qc.clear()
      qc.setQueryData(keys.setup, { needsSetup: false })
      await qc.fetchQuery({ queryKey: keys.me, queryFn: api.me })
      await navigate({ to: '/' })
    },
  })
  const tooShort = password.length > 0 && password.length < MIN_PASSWORD
  const mismatch = confirm.length > 0 && confirm !== password

  return (
    <AuthLayout title="Set up Servera" subtitle="Create the owner account for this installation.">
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          setTouched(true)
          if (password.length < MIN_PASSWORD || password !== confirm) return
          setup.mutate({ name: name.trim(), email: email.trim(), password })
        }}
      >
        <Field label="Name" htmlFor="name">
          <Input id="name" autoComplete="name" autoFocus value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Email" htmlFor="email">
          <Input id="email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <Field
          label="Password"
          htmlFor="password"
          hint={`At least ${MIN_PASSWORD} characters.`}
          error={(touched || tooShort) && password.length < MIN_PASSWORD ? `Use at least ${MIN_PASSWORD} characters.` : undefined}
        >
          <Input
            id="password"
            type="password"
            autoComplete="new-password"
            required
            aria-invalid={tooShort || undefined}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Field label="Confirm password" htmlFor="confirm" error={mismatch ? 'Passwords do not match.' : undefined}>
          <Input
            id="confirm"
            type="password"
            autoComplete="new-password"
            required
            aria-invalid={mismatch || undefined}
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>
        {setup.error && <ErrorState message={errorMessage(setup.error)} />}
        <Button type="submit" variant="primary" className="mt-1 w-full" loading={setup.isPending}>
          Create account
        </Button>
      </form>
    </AuthLayout>
  )
}
