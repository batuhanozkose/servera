import { Link, type ErrorComponentProps } from '@tanstack/react-router'
import { Button } from '@/components/ui/Button'
import { errorMessage } from '@/lib/api'

export function NotFound() {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center">
      <p className="font-mono text-sm text-fg-subtle">404</p>
      <h1 className="text-lg font-semibold">This page does not exist</h1>
      <Link to="/" className="text-[13px] text-accent-text hover:underline">
        Back to projects
      </Link>
    </div>
  )
}

export function RouteError({ error, reset }: ErrorComponentProps) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center" role="alert">
      <h1 className="text-lg font-semibold">Something went wrong</h1>
      <p className="max-w-md text-[13px] text-fg-muted">{errorMessage(error)}</p>
      <Button onClick={reset}>Try again</Button>
    </div>
  )
}
