import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorMessage } from './api'
import { withViewTransition } from './motion'
import { keys } from './queries'
import type { ProjectListItem } from './types'

/**
 * Star or unstar a project for the signed-in user (stored on the server, per user). The card
 * moves at once, as a view transition where the browser has them, and goes back if saving fails.
 */
export function useToggleFavorite() {
  const qc = useQueryClient()
  const set = (id: string, on: boolean) =>
    qc.setQueryData<ProjectListItem[]>(keys.projects, (list) => list?.map((p) => (p.id === id ? { ...p, favorite: on } : p)))
  const animate = withViewTransition
  return (p: Pick<ProjectListItem, 'id' | 'favorite'>) => {
    const on = !p.favorite
    animate(() => set(p.id, on))
    api.setFavorite(p.id, on).catch((e) => {
      animate(() => set(p.id, !on))
      toast.error(errorMessage(e))
    })
  }
}
