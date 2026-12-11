import { useState } from 'react'
import { cn } from '@/lib/cn'

/**
 * A GitHub account's avatar, from github.com/<login>.png. An organization's is a rounded square, a
 * person's a circle, as GitHub draws them; when it cannot be loaded, the account's initial stands in.
 */
export function GitHubAvatar({ login, organization, className }: { login: string; organization?: boolean; className?: string }) {
  const [broken, setBroken] = useState(false)
  const shape = organization ? 'rounded-[9px]' : 'rounded-full'
  if (broken || !login) {
    return (
      <span
        aria-hidden
        className={cn('inline-flex size-10 shrink-0 items-center justify-center bg-surface-3 text-[15px] font-semibold text-fg-muted', shape, className)}
      >
        {login.slice(0, 1).toUpperCase()}
      </span>
    )
  }
  return (
    <img
      src={`https://github.com/${encodeURIComponent(login)}.png?size=96`}
      alt=""
      draggable={false}
      onError={() => setBroken(true)}
      className={cn('size-10 shrink-0 object-cover', shape, className)}
    />
  )
}
