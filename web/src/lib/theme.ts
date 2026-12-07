// Theme preference: dark (default), light, or follow the operating system.
import { useEffect, useState } from 'react'

export type ThemePreference = 'dark' | 'light' | 'system'
const STORAGE_KEY = 'servera.theme'

function readPreference(): ThemePreference {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    if (v === 'light' || v === 'dark' || v === 'system') return v
  } catch {
    // storage unavailable
  }
  return 'system'
}

function apply(pref: ThemePreference) {
  const resolved =
    pref === 'system' ? (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark') : pref
  document.documentElement.dataset.theme = resolved
}

export function useTheme() {
  const [pref, setPref] = useState<ThemePreference>(readPreference)

  useEffect(() => {
    apply(pref)
    try {
      localStorage.setItem(STORAGE_KEY, pref)
    } catch {
      // storage unavailable
    }
    if (pref !== 'system') return
    const mq = matchMedia('(prefers-color-scheme: light)')
    const onChange = () => apply('system')
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [pref])

  return { preference: pref, setPreference: setPref }
}
