import type { ReactNode } from 'react'

/** Signing in is a single, calm column: the mark, one sentence, the form (experience.md). */
export function AuthLayout({ title, subtitle, children }: { title: string; subtitle: string; children: ReactNode }) {
  return (
    <main className="flex min-h-full items-center justify-center bg-bg px-4 py-12">
      <div className="w-full max-w-[360px] animate-rise">
        <div className="mb-8 flex flex-col items-center text-center">
          <svg viewBox="0 0 32 32" className="size-14" aria-hidden>
            <rect width="32" height="32" rx="8" className="fill-fg" />
            <path d="M10 11.5h12M10 16h12M10 20.5h8" className="stroke-bg" strokeWidth="2.5" strokeLinecap="round" />
          </svg>
          <h1 className="mt-6 text-[26px] leading-tight font-bold">{title}</h1>
          <p className="mt-2 text-[15px] text-fg-muted">{subtitle}</p>
        </div>
        {children}
      </div>
    </main>
  )
}
