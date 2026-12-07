import * as RT from '@radix-ui/react-tabs'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const TabsRoot = RT.Root
export const TabsContent = RT.Content

/** A segmented control: switches between views of the same thing (experience.md). */
export function TabsList({ children, className, label }: { children: ReactNode; className?: string; label: string }) {
  return (
    <div className={cn('pb-3', className)}>
      <RT.List
        aria-label={label}
        className="inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-[9px] bg-surface-2 p-0.5"
      >
        {children}
      </RT.List>
    </div>
  )
}

export function TabsTrigger({ value, children }: { value: string; children: ReactNode }) {
  return (
    <RT.Trigger
      value={value}
      className={cn(
        'inline-flex h-7 items-center gap-1.5 rounded-[7px] px-3 text-[12.5px] font-medium whitespace-nowrap text-fg-muted',
        'transition-[background-color,color,box-shadow] duration-150 hover:text-fg',
        'data-[state=active]:bg-[var(--segment)] data-[state=active]:text-fg',
        'data-[state=active]:shadow-[0_1px_3px_rgb(0_0_0/0.12),0_0_0_0.5px_var(--border)]',
      )}
    >
      {children}
    </RT.Trigger>
  )
}
