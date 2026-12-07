import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { Toaster } from 'sonner'
import { TooltipProvider } from '@/components/ui/Tooltip'
import { onUnauthorized } from '@/lib/api'
import { keys } from '@/lib/queries'
import { queryClient } from './queryClient'
import { router } from './router'

// A 401 anywhere means the session ended: drop cached data and go to the login page.
onUnauthorized(() => {
  queryClient.removeQueries({ queryKey: keys.me })
  if (router.state.location.pathname !== '/login') {
    void router.navigate({ to: '/login', search: { redirect: router.state.location.href } })
  }
})

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <RouterProvider router={router} />
        <Toaster
          position="bottom-right"
          theme="system"
          toastOptions={{
            classNames: {
              toast: '!bg-surface !border-border !text-fg !shadow-pop !rounded-lg !text-[13px]',
              description: '!text-fg-muted',
              error: '!text-danger',
            },
          }}
        />
      </TooltipProvider>
    </QueryClientProvider>
  )
}
