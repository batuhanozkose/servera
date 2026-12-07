import { createContext } from 'react'

export interface HeaderSlots {
  left: HTMLElement | null
  right: HTMLElement | null
}

export const HeaderSlotContext = createContext<HeaderSlots>({ left: null, right: null })
