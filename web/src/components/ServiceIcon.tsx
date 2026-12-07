import { Archive, Box, Container, Database } from 'lucide-react'
import { cn } from '@/lib/cn'
import { engineInfo } from '@/lib/serviceKind'
import type { Service, SourceConfig } from '@/lib/types'

function GitHubMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} fill="currentColor" aria-hidden>
      <path d="M12 .3a12 12 0 0 0-3.8 23.38c.6.12.83-.26.83-.57L9 21.07c-3.34.72-4.04-1.61-4.04-1.61-.55-1.39-1.34-1.76-1.34-1.76-1.08-.74.09-.73.09-.73 1.2.09 1.83 1.24 1.83 1.24 1.07 1.83 2.81 1.3 3.5 1 .1-.78.42-1.31.76-1.61-2.67-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.14-.3-.54-1.52.1-3.18 0 0 1-.32 3.3 1.23a11.5 11.5 0 0 1 6 0c2.28-1.55 3.29-1.23 3.29-1.23.64 1.66.24 2.88.12 3.18a4.65 4.65 0 0 1 1.23 3.22c0 4.61-2.8 5.63-5.48 5.92.42.36.81 1.1.81 2.22l-.01 3.29c0 .31.2.69.82.57A12 12 0 0 0 12 .3" />
    </svg>
  )
}

export function ServiceIcon({
  service,
  source,
  size = 'md',
  className,
}: {
  service: Pick<Service, 'template' | 'icon' | 'kind'>
  source?: SourceConfig
  size?: 'sm' | 'md' | 'lg'
  className?: string
}) {
  const engine = engineInfo(service)
  const box = size === 'sm' ? 'size-6 rounded-md' : size === 'lg' ? 'size-10 rounded-xl' : 'size-8 rounded-lg'
  const glyph = size === 'sm' ? 'size-3.5' : size === 'lg' ? 'size-5' : 'size-4'
  let content
  let style: React.CSSProperties | undefined
  if (service.kind === 'bucket') {
    style = { color: '#d9a326', backgroundColor: 'color-mix(in srgb, #d9a326 14%, transparent)' }
    content = <Archive className={glyph} />
  } else if (engine) {
    style = { color: engine.color, backgroundColor: `color-mix(in srgb, ${engine.color} 14%, transparent)` }
    content = <Database className={glyph} />
  } else if (source?.type === 'repo') {
    content = <GitHubMark className={glyph} />
  } else if (source?.type === 'image') {
    style = { color: '#1d91e6', backgroundColor: 'color-mix(in srgb, #1d91e6 14%, transparent)' }
    content = <Container className={glyph} />
  } else {
    content = <Box className={glyph} />
  }
  return (
    <span
      aria-hidden
      style={style}
      className={cn('inline-flex shrink-0 items-center justify-center border border-border bg-surface-2 text-fg', box, className)}
    >
      {content}
    </span>
  )
}

export { GitHubMark }
