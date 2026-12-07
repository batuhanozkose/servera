import { useContext, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { HeaderSlotContext } from './headerSlotContext'

/** Renders page-specific controls into the global top bar (breadcrumbs left, actions right). */
export function HeaderSlot({ side, children }: { side: 'left' | 'right'; children: ReactNode }) {
  const slots = useContext(HeaderSlotContext)
  const target = slots[side]
  return target ? createPortal(children, target) : null
}
