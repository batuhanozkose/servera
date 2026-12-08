import { createContext, useContext } from 'react'

/** The settings filter's text; a setting that does not match it hides itself. */
export const SettingsFilter = createContext('')

export function useMatches(...texts: Array<string | undefined>): boolean {
  const q = useContext(SettingsFilter).trim().toLowerCase()
  if (!q) return true
  return texts.some((t) => t?.toLowerCase().includes(q))
}
