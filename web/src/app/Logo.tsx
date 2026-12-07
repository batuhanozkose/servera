export function Logo({ withText = true }: { withText?: boolean }) {
  return (
    <span className="flex items-center gap-2">
      <svg viewBox="0 0 32 32" className="size-6" aria-hidden>
        <rect width="32" height="32" rx="8" className="fill-fg" />
        <path d="M10 11.5h12M10 16h12M10 20.5h8" className="stroke-bg" strokeWidth="2.5" strokeLinecap="round" />
      </svg>
      {withText && <span className="text-[14px] font-semibold tracking-tight">Servera</span>}
    </span>
  )
}
