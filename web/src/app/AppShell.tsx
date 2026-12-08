import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { Check, Keyboard, LogOut, Monitor, Moon, Sun } from 'lucide-react'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { StatusDot } from '@/components/ui/Badge'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { ImportRailwayDialog } from '@/features/projects/ImportRailwayDialog'
import { NewProjectDialog } from '@/features/projects/NewProjectDialog'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'
import { meQuery, useNodes, useProjects } from '@/lib/queries'
import { useTheme, type ThemePreference } from '@/lib/theme'
import { HeaderSlotContext, type HeaderSlots } from './headerSlotContext'
import { Logo } from './Logo'
import { ProjectLayout } from './ProjectLayout'
import { ShortcutsDialog } from './ShortcutsDialog'

/**
 * The window (experience.md, "Information architecture"): a sidebar of places that never
 * changes meaning, and the content of the selected place with its own toolbar.
 */
export function AppShell() {
  const [slots, setSlots] = useState<HeaderSlots>({ left: null, right: null })
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [newOpen, setNewOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)
  // Stable callback refs: inline ones would re-run on every render and loop through setState.
  const leftRef = useCallback((el: HTMLDivElement | null) => setSlots((s) => (s.left === el ? s : { ...s, left: el })), [])
  const rightRef = useCallback((el: HTMLDivElement | null) => setSlots((s) => (s.right === el ? s : { ...s, right: el })), [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (isTypingTarget(e.target)) return
      if (e.key === '?' && !e.metaKey && !e.ctrlKey) {
        e.preventDefault()
        setShortcutsOpen(true)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const path = useRouterState({ select: (s) => s.location.pathname })
  const projectId = /^\/projects\/([^/]+)/.exec(path)?.[1]

  const dialogs = (
    <>
      <ShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
      <NewProjectDialog open={newOpen} onOpenChange={setNewOpen} />
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </>
  )

  // Inside a project the window belongs to the project: its own bar, rail and places.
  if (projectId) {
    return (
      <HeaderSlotContext.Provider value={slots}>
        <ProjectLayout projectId={projectId} onNewProject={() => setNewOpen(true)} onShortcuts={() => setShortcutsOpen(true)} />
        {dialogs}
      </HeaderSlotContext.Provider>
    )
  }

  return (
    <HeaderSlotContext.Provider value={slots}>
      <div className="flex h-full min-w-[960px] flex-col bg-bg">
        <a
          href="#main"
          className="sr-only z-50 rounded-md bg-accent px-3 py-2 text-accent-fg focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
        >
          Skip to content
        </a>
        <TopBar onShortcuts={() => setShortcutsOpen(true)} />
        {/* Kept for pages that put a toolbar of their own here; it hides when empty. */}
        <header className="flex h-[52px] shrink-0 items-center gap-3 border-b border-border px-4 [&:not(:has(div>*))]:hidden">
          <div ref={leftRef} className="flex min-w-0 flex-1 items-center gap-1" />
          <div ref={rightRef} className="flex items-center gap-2" />
        </header>
        <main id="main" className="relative min-h-0 flex-1">
          <Outlet />
        </main>
      </div>
      {dialogs}
    </HeaderSlotContext.Provider>
  )
}

/**
 * The home window's one bar (experience.md, "Information architecture"): the logo, the three
 * places as tabs, and the account. There are too few places for a sidebar.
 */
function TopBar({ onShortcuts }: { onShortcuts: () => void }) {
  const me = useQuery(meQuery)
  const isOwner = me.data?.workspaces.some((w) => w.role === 'owner') ?? false
  const projects = useProjects()
  const nodes = useNodes(30_000)
  const offline = nodes.data?.filter((n) => !n.online).length ?? 0
  const path = useRouterState({ select: (s) => s.location.pathname })
  const attention = (projects.data ?? []).filter((p) => p.failing > 0).length

  return (
    <div className="sticky top-0 z-30 shrink-0 border-b border-border bg-bg/80 backdrop-blur-xl">
      <div className="mx-auto flex h-14 max-w-[1240px] items-center gap-8 px-10">
        <Link to="/" aria-label="Servera projects" className="rounded-md">
          <Logo />
        </Link>
        <nav aria-label="Places" className="flex items-center gap-1">
          <TopLink to="/" active={path === '/'}>
            Projects
            {attention > 0 && (
              <span className="rounded-full bg-danger-soft px-1.5 text-[11px] font-semibold text-danger tabular-nums" title={`${attention} need attention`}>
                {attention}
              </span>
            )}
          </TopLink>
          <TopLink to="/nodes" active={path.startsWith('/nodes')}>
            Servers
            {offline > 0 && <StatusDot info={{ label: 'Offline', tone: 'danger', busy: false }} className="size-[7px] [&>span]:size-[7px]" />}
          </TopLink>
          {isOwner && (
            <TopLink to="/settings" active={path.startsWith('/settings')}>
              Settings
            </TopLink>
          )}
        </nav>
        <div className="ml-auto">
          <AccountMenu onShortcuts={onShortcuts} compact side="bottom" />
        </div>
      </div>
    </div>
  )
}

function TopLink({ to, active, children }: { to: '/' | '/nodes' | '/settings'; active: boolean; children: ReactNode }) {
  return (
    <Link
      to={to}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'inline-flex h-8 items-center gap-1.5 rounded-full px-3.5 text-[13.5px] font-medium transition-colors',
        active ? 'bg-surface-2 text-fg' : 'text-fg-muted hover:text-fg',
      )}
    >
      {children}
    </Link>
  )
}

const themeIcons: Record<ThemePreference, typeof Sun> = { dark: Moon, light: Sun, system: Monitor }
const themeNames: Record<ThemePreference, string> = { light: 'Light', dark: 'Dark', system: 'Automatic' }

export function AccountMenu({
  onShortcuts,
  compact,
  side,
}: {
  onShortcuts: () => void
  compact?: boolean
  side?: 'top' | 'right' | 'bottom'
}) {
  const { data } = useQuery(meQuery)
  const { preference, setPreference } = useTheme()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const name = data?.user.name || data?.user.email || 'Account'
  const initials = (data?.user.name || data?.user.email || '?')
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase())
    .join('')
  return (
    <MenuRoot>
      <MenuTrigger
        aria-label="Account and appearance"
        title={compact ? name : undefined}
        className={cn(
          'flex items-center gap-2.5 text-left',
          compact ? 'size-9 justify-center rounded-full hover:bg-surface-2' : 'mt-1 h-10 w-full rounded-[8px] px-2 hover:bg-surface-3/70',
        )}
      >
        <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-fg text-[11px] font-semibold text-bg">
          {initials}
        </span>
        {!compact && (
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13px] font-medium">{name}</span>
            {data?.user.name && <span className="block truncate text-[11px] text-fg-subtle">{data.user.email}</span>}
          </span>
        )}
      </MenuTrigger>
      <MenuContent side={side ?? (compact ? 'right' : 'top')} align={compact ? 'end' : 'start'} className="min-w-56">
        <MenuLabel>Appearance</MenuLabel>
        {(['light', 'dark', 'system'] as const).map((t) => {
          const I = themeIcons[t]
          return (
            <MenuItem key={t} icon={<I />} onSelect={() => setPreference(t)}>
              <span className="flex-1">{themeNames[t]}</span>
              {preference === t && <Check className="size-3.5" />}
            </MenuItem>
          )
        })}
        <MenuSeparator />
        <MenuItem icon={<Keyboard />} onSelect={onShortcuts}>
          Keyboard Shortcuts
        </MenuItem>
        <MenuItem
          icon={<LogOut />}
          onSelect={() => {
            void api.logout().finally(() => {
              qc.clear()
              void navigate({ to: '/login', search: { redirect: undefined } })
            })
          }}
        >
          Sign Out
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}
