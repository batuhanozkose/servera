import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  Bot,
  Check,
  Copy,
  Database,
  FileCode2,
  Globe,
  KeyRound,
  Rocket,
  ScrollText,
  ShieldCheck,
  Sparkles,
  Terminal,
  type LucideIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { CopyField } from '@/components/ui/CopyField'
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from '@/components/ui/Tabs'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'

/**
 * The agents `servera mcp install --agent` configures, where each keeps its MCP servers, and its
 * brand colour for its badge (a colour of the AI accent's page: experience.md, "Colour").
 */
const AGENTS: Array<{ id: string; name: string; command: string; note: string; color: string }> = [
  { id: 'claude', name: 'Claude Code', command: 'servera mcp install', note: 'Registers it with claude mcp add, for your user (--project: this repository).', color: '#d97757' },
  { id: 'cursor', name: 'Cursor', command: 'servera mcp install --agent cursor', note: 'Writes ~/.cursor/mcp.json (--project: .cursor/mcp.json).', color: '#6b7280' },
  { id: 'vscode', name: 'VS Code', command: 'servera mcp install --agent vscode --project', note: 'Writes .vscode/mcp.json in this repository.', color: '#0078d4' },
  { id: 'codex', name: 'Codex', command: 'servera mcp install --agent codex', note: 'Writes ~/.codex/config.toml (--project: .codex/config.toml).', color: '#10a37f' },
  { id: 'gemini', name: 'Gemini CLI', command: 'servera mcp install --agent gemini', note: 'Writes ~/.gemini/settings.json (--project: .gemini/settings.json).', color: '#6f7ef5' },
  { id: 'windsurf', name: 'Windsurf', command: 'servera mcp install --agent windsurf', note: 'Writes ~/.codeium/windsurf/mcp_config.json.', color: '#14b8a6' },
]

const CAPABILITIES: Array<{ icon: LucideIcon; title: string; text: string; tint: string }> = [
  { icon: Rocket, title: 'Deploy', text: 'A directory, a repository or an image', tint: 'ai-tint-1' },
  { icon: Database, title: 'Databases', text: 'Postgres, MySQL, Redis, MongoDB, with backups', tint: 'ai-tint-2' },
  { icon: ScrollText, title: 'Logs', text: 'Build and runtime, and why a deploy failed', tint: 'ai-tint-3' },
  { icon: Globe, title: 'Domains', text: 'Domains, variables and TCP proxies', tint: 'ai-tint-1' },
  { icon: Activity, title: 'Operate', text: 'Metrics, commands in containers, restarts', tint: 'ai-tint-2' },
  { icon: FileCode2, title: 'Config as code', text: 'servera.ts, applied and generated', tint: 'ai-tint-3' },
]

/**
 * How to let an AI agent (Claude Code, Cursor, Codex…) deploy and operate projects on this
 * installation: one prompt that has the agent set itself up, the same steps by hand, a token for
 * agents without a browser, and what to put in a repository. Agents act through the servera CLI's
 * MCP server, with the rights of the person who signs in. The page wears the AI accent.
 */
export function AgentsPage() {
  const origin = window.location.origin
  const install = `curl -fsSL ${origin}/cli/install.sh | sh`
  const prompt = [
    'Set up Servera for this project and deploy it:',
    `1. Install the Servera CLI: ${install}`,
    `2. Sign in with \`servera login ${origin}\`. It shows a code; tell me, and I approve it in the browser.`,
    '3. Add its MCP server for yourself: `servera mcp install` (or `--agent <yours>`), then reload your tools.',
    '4. With the servera tools, create a project, add the databases this code uses (Postgres, MySQL, Redis…), set its variables from theirs, deploy this directory, give it a domain, and tell me the URL.',
    'Ask me before deleting anything.',
  ].join('\n')

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1240px] px-10 pt-8 pb-24">
        <h1 className="sr-only">Agents</h1>

        <section className="ai-wash relative overflow-hidden rounded-[28px] px-10 pt-10 pb-9">
          <div className="grid grid-cols-1 items-start gap-10 lg:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)]">
            <div className="pt-1">
              <span className="ai-badge inline-flex h-7 items-center gap-1.5 rounded-full px-3 text-[12px] font-semibold">
                <Sparkles className="size-3.5" />
                MCP · CLI · API
              </span>
              <h2 className="mt-5 text-[34px] leading-[1.1] font-semibold tracking-[-0.02em]">
                Let your <span className="ai-text">AI agent</span> run your projects.
              </h2>
              <p className="mt-4 max-w-[460px] text-[14.5px] leading-relaxed text-fg-muted">
                It creates services and databases, deploys, reads logs and fixes what failed, through the{' '}
                <span className="font-medium text-fg">servera</span> CLI&apos;s MCP server, with the rights of whoever signs it in.
                Everything it does shows here like your own changes.
              </p>
              <div className="mt-6 flex flex-wrap gap-2">
                {AGENTS.map((a) => (
                  <span
                    key={a.id}
                    className="inline-flex h-8 items-center gap-2 rounded-full bg-bg/70 pr-3.5 pl-1.5 text-[12.5px] font-medium shadow-[0_0_0_1px_var(--border)] backdrop-blur"
                  >
                    <span
                      className="flex size-5 items-center justify-center rounded-full text-[10.5px] font-bold text-white"
                      style={{ backgroundColor: a.color }}
                      aria-hidden
                    >
                      {a.name[0]}
                    </span>
                    {a.name}
                  </span>
                ))}
              </div>
            </div>

            <div>
              <p className="mb-2.5 flex items-center gap-2 text-[13px] font-semibold">
                <Bot className="size-4 text-fg-muted" />
                Paste this into your agent
              </p>
              <PromptBlock text={prompt} glow />
              <p className="mt-3 text-[12.5px] leading-snug text-fg-muted">
                It installs the CLI, asks you to approve its sign-in on this dashboard, and sets up the rest.
              </p>
            </div>
          </div>
        </section>

        <div className="mt-6 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {CAPABILITIES.map(({ icon: Icon, title, text, tint }) => (
            <div key={title} className="flex items-center gap-3.5 rounded-[18px] bg-surface-2/60 px-4 py-3.5">
              <span className={cn('flex size-10 shrink-0 items-center justify-center rounded-[12px]', tint)}>
                <Icon className="size-[18px]" />
              </span>
              <span className="min-w-0">
                <span className="block text-[13.5px] font-semibold">{title}</span>
                <span className="block truncate text-[12.5px] text-fg-muted">{text}</span>
              </span>
            </div>
          ))}
        </div>

        <div className="mt-6 grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,1fr)_340px]">
          <div className="flex min-w-0 flex-col gap-6">
            <Card icon={<Terminal className="size-4" />} title="Or set it up yourself" text="Three commands, once per computer.">
              <ol className="flex flex-col gap-5">
                <Step n={1} title="Install the CLI" text="It matches this installation's version and is checked against the release's checksums.">
                  <CopyField value={install} />
                </Step>
                <Step n={2} title="Sign in" text="Opens this dashboard to approve the code it shows. The token stays on your computer.">
                  <CopyField value={`servera login ${origin}`} />
                </Step>
                <Step n={3} title="Add the MCP server to your agent">
                  <TabsRoot defaultValue="claude">
                    <TabsList label="Agent">
                      {AGENTS.map((a) => (
                        <TabsTrigger key={a.id} value={a.id}>
                          <span className="size-2 rounded-full" style={{ backgroundColor: a.color }} aria-hidden />
                          {a.name}
                        </TabsTrigger>
                      ))}
                    </TabsList>
                    {AGENTS.map((a) => (
                      <TabsContent key={a.id} value={a.id} className="flex flex-col gap-2">
                        <CopyField value={a.command} />
                        <p className="px-1 text-[12.5px] text-fg-muted">{a.note} Any other agent that starts stdio servers:</p>
                        <CopyField value={'{ "mcpServers": { "servera": { "command": "servera", "args": ["mcp"] } } }'} />
                      </TabsContent>
                    ))}
                  </TabsRoot>
                </Step>
              </ol>
            </Card>

            <Card
              icon={<KeyRound className="size-4" />}
              title="Agents without a browser"
              text="CI jobs, servers and cloud agents sign in with a token instead: scoped to the projects it needs, with the least role that does the job, and an expiry."
            >
              <div className="flex flex-col gap-2">
                <CopyField value={`export SERVERA_URL=${origin}`} />
                <CopyField value="export SERVERA_TOKEN=srv_…" />
                <p className="px-1 text-[12.5px] text-fg-muted">
                  Create the token in{' '}
                  <Link to="/settings" hash="tokens" className="font-medium text-accent-text hover:underline">
                    Settings → API tokens
                  </Link>{' '}
                  or a project&apos;s Settings → Tokens; the MCP server and every CLI command read these variables.
                </p>
              </div>
            </Card>

            <Card
              icon={<FileCode2 className="size-4" />}
              title="Describe the project in its repository"
              text="An agent that finds these files knows how the project is deployed, and so does the next one."
            >
              <div className="flex flex-col gap-2">
                <p className="px-1 text-[12.5px] text-fg-muted">
                  <span className="font-mono text-fg">servera.ts</span>: the services, databases, variables and domains, applied
                  with <span className="font-mono text-fg">servera config apply</span>.{' '}
                  <span className="font-mono text-fg">servera config generate</span> writes it from what runs now.
                </p>
                <p className="px-1 text-[12.5px] text-fg-muted">
                  <span className="font-mono text-fg">AGENTS.md</span>, a note for agents:
                </p>
                <PromptBlock
                  text={[
                    '## Deploying',
                    `This project runs on Servera (${origin}). Use the servera MCP tools or the CLI:`,
                    '- `servera up` deploys this directory; `servera logs` and `servera status` show how it runs.',
                    '- Infrastructure is in servera.ts: change it there, then `servera config apply`.',
                    '- Never print or commit secrets; variables hold them.',
                  ].join('\n')}
                />
              </div>
            </Card>
          </div>

          <aside className="flex flex-col gap-6">
            <Card icon={<ShieldCheck className="size-4" />} title="Within limits">
              <ul className="flex flex-col gap-2.5 text-[12.5px] leading-snug text-fg-muted">
                {[
                  'An agent has at most the rights of the person or token it signs in with.',
                  'Deleting a project, environment or service needs its name typed again, and agents ask before destructive tools.',
                  'Revoke a token and its agent stops at once.',
                ].map((t) => (
                  <li key={t} className="flex gap-2">
                    <Check className="mt-0.5 size-3.5 shrink-0 text-success" />
                    {t}
                  </li>
                ))}
              </ul>
              <p className="mt-3 text-[12.5px] leading-snug text-fg-muted">
                Nearly 90 tools, named like Railway&apos;s, so habits carry over.
              </p>
            </Card>
            <ConnectedAgents />
          </aside>
        </div>
      </div>
    </div>
  )
}

/** The tokens agents sign in with: CLI sign-ins and the user's own tokens, by last use. */
function ConnectedAgents() {
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: api.tokens })
  const list = [...(tokens.data ?? [])].sort((a, b) => (b.lastUsedAt ?? '').localeCompare(a.lastUsedAt ?? ''))
  return (
    <Card title="Signed in">
      {tokens.isPending ? (
        <p className="text-[12.5px] text-fg-muted">Loading…</p>
      ) : list.length === 0 ? (
        <p className="text-[12.5px] text-fg-muted">No CLI or agent has signed in yet.</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {list.slice(0, 6).map((t) => (
            <li key={t.id} className="flex items-baseline justify-between gap-3 text-[13px]">
              <span className="min-w-0 truncate">{t.name}</span>
              <span className="shrink-0 text-[12px] text-fg-muted">{t.lastUsedAt ? relativeTime(t.lastUsedAt) : 'never used'}</span>
            </li>
          ))}
        </ul>
      )}
      <Link to="/settings" hash="tokens" className="mt-3 inline-block text-[12.5px] font-medium text-accent-text hover:underline">
        Manage and revoke
      </Link>
    </Card>
  )
}

function Card({ icon, title, text, children }: { icon?: ReactNode; title: string; text?: string; children: ReactNode }) {
  return (
    <section className="rounded-[20px] bg-surface-2/60 p-6">
      <h2 className="flex items-center gap-2 text-[15px] font-semibold">
        {icon && <span className="text-fg-muted">{icon}</span>}
        {title}
      </h2>
      {text && <p className="mt-1 mb-4 text-[13px] leading-snug text-fg-muted">{text}</p>}
      {!text && <div className="mb-3" />}
      {children}
    </section>
  )
}

function Step({ n, title, text, children }: { n: number; title: string; text?: string; children: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span className="ai-badge flex size-6 shrink-0 items-center justify-center rounded-full text-[12px] font-semibold tabular-nums">
        {n}
      </span>
      <div className="min-w-0 flex-1">
        <p className="text-[13.5px] font-medium">{title}</p>
        {text && <p className="mt-0.5 mb-2 text-[12.5px] text-fg-muted">{text}</p>}
        {!text && <div className="mb-2" />}
        {children}
      </div>
    </li>
  )
}

/** A block of text to paste somewhere, with one copy button; glow: the AI accent's turning border. */
function PromptBlock({ text, glow }: { text: string; glow?: boolean }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className={cn('relative rounded-[16px]', glow && 'ai-glow')}>
      <pre
        className={cn(
          'overflow-x-auto rounded-[16px] bg-bg px-4 py-3.5 pr-24 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap',
          !glow && 'shadow-[inset_0_0_0_1px_var(--border)]',
        )}
      >
        {text}
      </pre>
      <button
        type="button"
        onClick={() => {
          void navigator.clipboard.writeText(text)
          setCopied(true)
          setTimeout(() => setCopied(false), 1600)
        }}
        className={cn(
          'absolute top-2.5 right-2.5 inline-flex h-7 items-center gap-1.5 rounded-[8px] px-2.5 text-[12px] font-semibold transition-opacity',
          glow ? 'ai-badge hover:opacity-90' : 'bg-surface-2 font-medium shadow-[0_0_0_1px_var(--border)] hover:bg-surface-3',
        )}
      >
        {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
        {copied ? 'Copied' : 'Copy'}
      </button>
    </div>
  )
}
