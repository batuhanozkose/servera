import { MutationCache, QueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { errorMessage, isApiError } from '@/lib/api'

declare module '@tanstack/react-query' {
  interface Register {
    mutationMeta: {
      /** Set to true when the caller shows its own error UI. */
      silent?: boolean
    }
  }
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 2000,
      refetchOnWindowFocus: true,
      retry: (count, err) => {
        if (isApiError(err) && err.status >= 400 && err.status < 500) return false
        return count < 2
      },
    },
  },
  mutationCache: new MutationCache({
    onError: (err, _vars, _ctx, mutation) => {
      if (mutation.meta?.silent) return
      if (isApiError(err) && err.status === 401) return
      toast.error(errorMessage(err))
    },
  }),
})
