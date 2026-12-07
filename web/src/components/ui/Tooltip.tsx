import * as RT from '@radix-ui/react-tooltip'
import type { ReactNode } from 'react'

export function TooltipProvider({ children }: { children: ReactNode }) {
  return (
    <RT.Provider delayDuration={300} skipDelayDuration={100}>
      {children}
    </RT.Provider>
  )
}

export function Tooltip({
  content,
  children,
  side = 'top',
}: {
  content: ReactNode
  children: ReactNode
  side?: 'top' | 'bottom' | 'left' | 'right'
}) {
  return (
    <RT.Root>
      <RT.Trigger asChild>{children}</RT.Trigger>
      <RT.Portal>
        <RT.Content
          side={side}
          sideOffset={6}
          className="z-[100] max-w-xs rounded-md border border-border bg-surface-3 px-2 py-1 text-xs text-fg shadow-pop animate-fade-in"
        >
          {content}
        </RT.Content>
      </RT.Portal>
    </RT.Root>
  )
}
