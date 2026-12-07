import * as RD from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const DialogRoot = RD.Root
export const DialogTrigger = RD.Trigger
export const DialogClose = RD.Close

export function DialogContent({
  title,
  description,
  children,
  className,
  hideClose,
  size = 'md',
}: {
  title: ReactNode
  description?: ReactNode
  children: ReactNode
  className?: string
  hideClose?: boolean
  size?: 'md' | 'lg' | 'xl'
}) {
  return (
    <RD.Portal>
      <RD.Overlay className="fixed inset-0 z-50 bg-overlay backdrop-blur-[2px] animate-fade-in" />
      <RD.Content
        onOpenAutoFocus={(e) => {
          // Focus the first form field rather than the close button in the header.
          const field = (e.currentTarget as HTMLElement | null)?.querySelector<HTMLElement>(
            'input:not([type=hidden]):not([disabled]):not([readonly]), textarea:not([disabled]), select:not([disabled])',
          )
          if (field) {
            e.preventDefault()
            field.focus()
          }
        }}
        className={cn(
          'fixed top-[10vh] left-1/2 z-50 w-[calc(100vw-2rem)] -translate-x-1/2 rounded-xl border border-border',
          { md: 'max-w-md', lg: 'max-w-xl', xl: 'max-w-2xl' }[size],
          'bg-surface p-5 shadow-pop animate-fade-in focus:outline-none',
          className,
        )}
      >
        <div className="mb-4 flex items-start justify-between gap-4">
          <div className="min-w-0">
            <RD.Title className="text-[15px] font-semibold tracking-tight">{title}</RD.Title>
            {description ? (
              <RD.Description className="mt-1 text-[13px] text-fg-muted">{description}</RD.Description>
            ) : (
              <RD.Description className="sr-only">{typeof title === 'string' ? title : 'Dialog'}</RD.Description>
            )}
          </div>
          {!hideClose && (
            <RD.Close
              aria-label="Close"
              className="-mt-1 -mr-1 inline-flex size-7 items-center justify-center rounded-md text-fg-muted hover:bg-surface-2 hover:text-fg"
            >
              <X className="size-4" />
            </RD.Close>
          )}
        </div>
        {children}
      </RD.Content>
    </RD.Portal>
  )
}

export function DialogFooter({ children }: { children: ReactNode }) {
  return <div className="mt-5 flex items-center justify-end gap-2">{children}</div>
}
