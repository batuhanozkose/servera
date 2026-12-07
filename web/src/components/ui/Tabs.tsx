import * as RT from '@radix-ui/react-tabs'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const TabsRoot = RT.Root
export const TabsContent = RT.Content

export function TabsList({ children, className, label }: { children: ReactNode; className?: string; label: string }) {
  return (
    <RT.List aria-label={label} className={cn('flex items-center gap-1 overflow-x-auto border-b border-border', className)}>
      {children}
    </RT.List>
  )
}

export function TabsTrigger({ value, children }: { value: string; children: ReactNode }) {
  return (
    <RT.Trigger
      value={value}
      className={cn(
        'relative -mb-px inline-flex h-9 items-center gap-1.5 border-b-2 border-transparent px-2.5 text-[13px] font-medium whitespace-nowrap text-fg-muted',
        'transition-colors hover:text-fg data-[state=active]:border-fg data-[state=active]:text-fg',
      )}
    >
      {children}
    </RT.Trigger>
  )
}
