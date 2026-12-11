import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { API_BASE, api } from '@/lib/api'

/** How a template app's mark is drawn: a one-colour mask in `color`, or a full-colour logo. */
export type StackMarkInfo = { src: string; color?: string; full?: boolean }

/**
 * The marks of the templates' apps, by icon id (ADR 0040): each template's icon.svg is served by
 * the control plane, so a new template's mark needs no change here.
 */
export function useStackMarks(): Record<string, StackMarkInfo> {
  const { data } = useQuery({ queryKey: ['stacks'], queryFn: api.stacks, staleTime: Infinity })
  return useMemo(
    () =>
      Object.fromEntries(
        (data ?? []).map((st) => [st.icon, { src: `${API_BASE}/stacks/${st.key}/icon.svg`, color: st.mark?.color, full: st.mark?.full }]),
      ),
    [data],
  )
}
