import type { ComponentProps, ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Button } from './Button'

/** A check that draws itself (about 300 ms, ease-out): the success mark used across the app. */
export function DrawnCheck({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={cn('size-3.5', className)} fill="none" aria-hidden>
      <path d="M3.5 8.5l3 3 6-7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" pathLength={1} className="animate-check-draw [stroke-dasharray:1]" />
    </svg>
  )
}

/**
 * A button that answers in place when its action succeeds: for a moment it shows a drawn check and
 * says what happened ("Saved"), then goes back. The confirmation sits where the person acted,
 * instead of a toast elsewhere on the screen.
 */
export function DoneButton({
  done,
  doneLabel,
  children,
  icon,
  className,
  ...rest
}: ComponentProps<typeof Button> & { done: boolean; doneLabel: string; children: ReactNode }) {
  return (
    <Button
      {...rest}
      icon={done ? <DrawnCheck /> : icon}
      aria-live="polite"
      aria-label={done ? doneLabel : typeof children === 'string' ? children : undefined}
      className={cn('transition-[background-color,color,box-shadow] duration-200', done && 'pointer-events-none', className)}
    >
      <span key={done ? 'done' : 'idle'} className="animate-label-in">
        {done ? doneLabel : children}
      </span>
    </Button>
  )
}
