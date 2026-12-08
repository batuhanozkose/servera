import { useNavigate } from '@tanstack/react-router'
import { SERVICE_TABS, type ServiceTab } from '@/app/router'
import type { Attention } from '@/lib/types'

/** Where an item is fixed, in words: the button that takes you there. */
export function attentionPlace(a: Attention): string {
  if (a.tab === 'variables') return 'Variables'
  if (a.section === 'networking') return 'Domains'
  if (a.section === 'source') return 'Source'
  return 'Settings'
}

/** Opens the inspector of a service where an item is fixed: its tab, and the Settings section. */
export function useOpenAttention(projectId: string) {
  const navigate = useNavigate()
  return (serviceId: string, a: Attention) => {
    const tab = SERVICE_TABS.includes(a.tab as ServiceTab) ? (a.tab as ServiceTab) : 'overview'
    void navigate({
      to: '/projects/$projectId',
      params: { projectId },
      search: (prev) => ({ ...prev, service: serviceId, tab, section: a.section, deployment: undefined }),
    })
  }
}
