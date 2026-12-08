import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Spinner } from './Spinner'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'destructive' | 'outline'
type Size = 'xs' | 'sm' | 'md'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  loading?: boolean
  icon?: ReactNode
}

// One filled (accent) button per view at most; the rest are raised or plain (experience.md).
const variants: Record<Variant, string> = {
  primary: 'bg-accent text-accent-fg hover:bg-accent-hover active:scale-[0.98]',
  secondary: 'bg-surface-2 text-fg hover:bg-surface-3 active:scale-[0.98]',
  outline: 'bg-surface text-fg shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2 active:scale-[0.98]',
  ghost: 'text-fg-muted hover:text-fg hover:bg-surface-2',
  danger: 'bg-danger-strong text-white hover:brightness-110 active:scale-[0.98]',
  // Lists and settings: red text on a hairline; the filled red is kept for the final confirmation.
  destructive:
    'text-danger shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--danger)_40%,transparent)] hover:bg-danger-soft active:scale-[0.98]',
}

const sizes: Record<Size, string> = {
  xs: 'h-6 px-2 text-xs gap-1 rounded-md',
  sm: 'h-7 px-3 text-[13px] gap-1.5 rounded-lg',
  md: 'h-9 px-4 text-[13.5px] gap-2 rounded-[11px]',
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'secondary', size = 'md', loading, icon, className, children, disabled, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={cn(
        'inline-flex shrink-0 select-none items-center justify-center font-medium whitespace-nowrap transition-[background-color,color,transform] duration-150',
        'disabled:pointer-events-none disabled:opacity-50',
        variants[variant],
        sizes[size],
        className,
      )}
      {...rest}
    >
      {loading ? <Spinner className="size-3.5" /> : icon}
      {children}
    </button>
  )
})
