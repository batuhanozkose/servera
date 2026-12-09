import claude from '@/assets/agents/claude.svg'
import codex from '@/assets/agents/codex.svg'
import cursor from '@/assets/agents/cursor.svg'
import gemini from '@/assets/agents/gemini.svg'
import vscode from '@/assets/agents/vscode.svg'
import windsurf from '@/assets/agents/windsurf.svg'
import { Braces } from 'lucide-react'
import { cn } from '@/lib/cn'

/** Each agent's mark on its brand's tile, as its app icon shows it (assets/agents/README.md). */
const MARKS: Record<string, { src: string; tile: string; light?: boolean }> = {
  claude: { src: claude, tile: '#d97757' },
  cursor: { src: cursor, tile: '#0b0b0c' },
  vscode: { src: vscode, tile: '#ffffff', light: true },
  codex: { src: codex, tile: '#0b0b0c' },
  gemini: { src: gemini, tile: '#ffffff', light: true },
  windsurf: { src: windsurf, tile: '#0b100f' },
}

export function AgentMark({ id, size = 24, className }: { id: string; size?: number; className?: string }) {
  const m = MARKS[id]
  return (
    <span
      aria-hidden
      className={cn(
        'agent-mark inline-flex shrink-0 items-center justify-center rounded-[26%]',
        !m && 'bg-surface-3 text-fg-muted',
        className,
      )}
      style={{ width: size, height: size, backgroundColor: m?.tile }}
    >
      {m ? (
        <img src={m.src} alt="" className="select-none" style={{ width: size * (m.light ? 0.64 : 0.58), height: size * (m.light ? 0.64 : 0.58) }} draggable={false} />
      ) : (
        <Braces style={{ width: size * 0.55, height: size * 0.55 }} />
      )}
    </span>
  )
}
