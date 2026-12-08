import type { ReactNode } from 'react'
import { Mark } from '@/app/Logo'

/**
 * Signing in is a single, calm column: the mark, one sentence, the form (experience.md). The mark
 * opens its road once as the page appears (docs/brand.md).
 */
export function AuthLayout({ title, subtitle, children }: { title: string; subtitle: string; children: ReactNode }) {
  return (
    <main className="flex min-h-full items-center justify-center bg-bg px-4 py-12">
      <div className="w-full max-w-[360px] animate-rise">
        <div className="mb-8 flex flex-col items-center text-center">
          <Mark animated="open" className="size-14 text-fg" />
          <h1 className="mt-6 text-[26px] leading-tight font-bold">{title}</h1>
          <p className="mt-2 text-[15px] text-fg-muted">{subtitle}</p>
        </div>
        {children}
      </div>
    </main>
  )
}
