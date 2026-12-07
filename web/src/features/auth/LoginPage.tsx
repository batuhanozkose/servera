import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import { AuthLayout } from './AuthLayout'

export function LoginPage() {
  const search = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const login = useMutation({
    mutationFn: api.login,
    meta: { silent: true },
    onSuccess: async () => {
      qc.clear()
      await qc.fetchQuery({ queryKey: keys.me, queryFn: api.me })
      await navigate({ to: search.redirect ?? '/' })
    },
  })

  return (
    <AuthLayout title="Log in to Servera" subtitle="Welcome back. Enter your credentials to continue.">
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          login.mutate({ email: email.trim(), password })
        }}
      >
        <Field label="Email" htmlFor="email">
          <Input
            id="email"
            type="email"
            autoComplete="username"
            autoFocus
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>
        <Field label="Password" htmlFor="password">
          <Input
            id="password"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        {login.error && <ErrorState message={errorMessage(login.error)} />}
        <Button type="submit" variant="primary" className="mt-1 w-full" loading={login.isPending}>
          Log in
        </Button>
      </form>
    </AuthLayout>
  )
}
