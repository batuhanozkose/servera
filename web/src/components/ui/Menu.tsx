import * as DM from '@radix-ui/react-dropdown-menu'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const MenuRoot = DM.Root
export const MenuTrigger = DM.Trigger

export function MenuContent({
  children,
  align = 'end',
  className,
  onCloseAutoFocus,
}: {
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  className?: string
  /** Call preventDefault() to keep focus where it is, e.g. when an item opened a dialog. */
  onCloseAutoFocus?: (e: Event) => void
}) {
  return (
    <DM.Portal>
      <DM.Content
        align={align}
        sideOffset={6}
        onCloseAutoFocus={onCloseAutoFocus}
        className={cn(
          'z-50 min-w-44 rounded-lg border border-border bg-surface p-1 shadow-pop animate-fade-in',
          className,
        )}
      >
        {children}
      </DM.Content>
    </DM.Portal>
  )
}

export function MenuItem({
  children,
  onSelect,
  icon,
  danger,
  disabled,
}: {
  children: ReactNode
  onSelect?: () => void
  icon?: ReactNode
  danger?: boolean
  disabled?: boolean
}) {
  return (
    <DM.Item
      disabled={disabled}
      onSelect={onSelect}
      className={cn(
        'flex h-8 cursor-default items-center gap-2 rounded-md px-2 text-[13px] outline-none select-none',
        'data-[disabled]:opacity-50 data-[highlighted]:bg-surface-2',
        danger ? 'text-danger' : 'text-fg',
      )}
    >
      {icon && <span className="text-fg-muted [&>svg]:size-4">{icon}</span>}
      {children}
    </DM.Item>
  )
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DM.Label className="px-2 pt-1.5 pb-1 text-[11px] font-medium tracking-wide text-fg-subtle uppercase">{children}</DM.Label>
}

export function MenuSeparator() {
  return <DM.Separator className="my-1 h-px bg-border" />
}
