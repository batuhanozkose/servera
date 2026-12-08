import * as RP from '@radix-ui/react-popover'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const PopoverRoot = RP.Root
export const PopoverTrigger = RP.Trigger
export const PopoverClose = RP.Close

/** A floating panel in the menus' material: pickers with search, small feeds. */
export function PopoverContent({
  children,
  align = 'start',
  side = 'bottom',
  className,
}: {
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  side?: 'top' | 'bottom' | 'left' | 'right'
  className?: string
}) {
  return (
    <RP.Portal>
      <RP.Content
        align={align}
        side={side}
        sideOffset={8}
        className={cn(
          'z-50 w-72 overflow-hidden rounded-[14px] bg-material shadow-pop backdrop-blur-xl backdrop-saturate-150 animate-fade-in focus:outline-none',
          className,
        )}
      >
        {children}
      </RP.Content>
    </RP.Portal>
  )
}
