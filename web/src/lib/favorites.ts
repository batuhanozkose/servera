import { useQueryClient } from '@tanstack/react-query'
import { flushSync } from 'react-dom'
import { toast } from 'sonner'
import { api, errorMessage } from './api'
import { keys } from './queries'
import type { ProjectListItem } from './types'

type ViewTransitionDocument = Document & { startViewTransition?: (cb: () => void) => unknown }

/**
 * Star or unstar a project for the signed-in user (stored on the server, per user). The card
 * moves at once, as a view transition where the browser has them, and goes back if saving fails.
 */
export function useToggleFavorite() {
  const qc = useQueryClient()
  const set = (id: string, on: boolean) =>
    qc.setQueryData<ProjectListItem[]>(keys.projects, (list) => list?.map((p) => (p.id === id ? { ...p, favorite: on } : p)))
  const animate = (fn: () => void) => {
    const doc = document as ViewTransitionDocument
    if (doc.startViewTransition && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      doc.startViewTransition(() => flushSync(fn))
    } else {
      fn()
    }
  }
  return (p: Pick<ProjectListItem, 'id' | 'favorite'>) => {
    const on = !p.favorite
    animate(() => set(p.id, on))
    api.setFavorite(p.id, on).catch((e) => {
      animate(() => set(p.id, !on))
      toast.error(errorMessage(e))
    })
  }
}
