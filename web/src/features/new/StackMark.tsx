import directus from '@/assets/stacks/directus.svg'
import ghost from '@/assets/stacks/ghost.svg'
import gitea from '@/assets/stacks/gitea.svg'
import metabase from '@/assets/stacks/metabase.svg'
import n8n from '@/assets/stacks/n8n.svg'
import umami from '@/assets/stacks/umami.svg'
import uptimekuma from '@/assets/stacks/uptimekuma.svg'
import { Layers } from 'lucide-react'
import { cn } from '@/lib/cn'

/** Each stack app's mark and brand colour (assets/stacks/README.md); dark brands take the text colour. */
const MARKS: Record<string, { src: string; color: string }> = {
  n8n: { src: n8n, color: '#ff91ac' },
  uptimekuma: { src: uptimekuma, color: '#5cdd8b' },
  umami: { src: umami, color: 'var(--fg)' },
  metabase: { src: metabase, color: '#509ee3' },
  gitea: { src: gitea, color: '#609926' },
  ghost: { src: ghost, color: 'var(--fg)' },
  directus: { src: directus, color: 'var(--fg)' },
}

/** A stack's mark, drawn in its colour. */
export function StackMark({ icon, className }: { icon: string; className?: string }) {
  const m = MARKS[icon]
  if (!m) return <Layers className={cn('text-fg-muted', className)} aria-hidden />
  return (
    <span
      aria-hidden
      className={cn('inline-block shrink-0', className)}
      style={{
        backgroundColor: m.color,
        maskImage: `url(${JSON.stringify(m.src)})`,
        WebkitMaskImage: `url(${JSON.stringify(m.src)})`,
        maskSize: 'contain',
        WebkitMaskSize: 'contain',
        maskRepeat: 'no-repeat',
        WebkitMaskRepeat: 'no-repeat',
        maskPosition: 'center',
      }}
    />
  )
}
