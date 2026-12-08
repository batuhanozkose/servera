import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { Check, Download, Keyboard, LayoutGrid, LogOut, Monitor, Moon, Plus, Server, Settings, Sun } from 'lucide-react'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { StatusDot } from '@/components/ui/Badge'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { ImportRailwayDialog } from '@/features/projects/ImportRailwayDialog'
import { NewProjectDialog } from '@/features/projects/NewProjectDialog'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'
import { projectState } from '@/lib/projectState'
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
      <div className="flex h-full min-w-[960px] bg-bg">
        <a
          href="#main"
          className="sr-only z-50 rounded-md bg-accent px-3 py-2 text-accent-fg focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
        >
          Skip to content
        </a>
        <Sidebar
          onNewProject={() => setNewOpen(true)}
          onImport={() => setImportOpen(true)}
          onShortcuts={() => setShortcutsOpen(true)}
        />
        <div className="relative flex min-w-0 flex-1 flex-col">
          {/* The content's toolbar: pages put their title and actions here; it hides when empty. */}
          <header className="flex h-[52px] shrink-0 items-center gap-3 border-b border-border px-4 [&:not(:has(div>*))]:hidden">
            <div ref={leftRef} className="flex min-w-0 flex-1 items-center gap-1" />
            <div ref={rightRef} className="flex items-center gap-2" />
          </header>
          <main id="main" className="relative min-h-0 flex-1">
            <Outlet />
          </main>
        </div>
      </div>
      {dialogs}
    </HeaderSlotContext.Provider>
  )
}

function Sidebar({
  onNewProject,
  onImport,
  onShortcuts,
}: {
  onNewProject: () => void
  onImport: () => void
  onShortcuts: () => void
}) {
  const me = useQuery(meQuery)
  const isOwner = me.data?.workspaces.some((w) => w.role === 'owner') ?? false
  const projects = useProjects()
  const nodes = useNodes(30_000)
  const offline = nodes.data?.filter((n) => !n.online).length ?? 0
  const path = useRouterState({ select: (s) => s.location.pathname })

  return (
    <nav
      aria-label="Sidebar"
      className="flex w-[244px] shrink-0 flex-col border-r border-border bg-bg-subtle/80 backdrop-blur-xl"
    >
      <div className="flex h-[52px] shrink-0 items-center px-4">
        <Link to="/" aria-label="Servera overview" className="rounded-md">
          <Logo />
        </Link>
      </div>

      <div className="px-2.5">
        <SidebarLink to="/" active={path === '/'} icon={<LayoutGrid />}>
          Overview
        </SidebarLink>
      </div>

      <div className="mt-5 flex items-center justify-between px-[18px] pb-1">
        <h2 className="text-[11px] font-semibold text-fg-subtle">Projects</h2>
        <MenuRoot>
          <MenuTrigger
            aria-label="Add a project"
            className="-mr-1 inline-flex size-6 items-center justify-center rounded-md text-fg-muted hover:bg-surface-3 hover:text-fg"
          >
            <Plus className="size-3.5" />
          </MenuTrigger>
          <MenuContent align="end">
            <MenuItem icon={<Plus />} onSelect={onNewProject}>
              New Project…
            </MenuItem>
            <MenuItem icon={<Download />} onSelect={onImport}>
              Import from Railway…
            </MenuItem>
          </MenuContent>
        </MenuRoot>
      </div>
      <ul className="min-h-0 flex-1 overflow-y-auto px-2.5 pb-3">
        {projects.data?.map((p) => {
          const state = projectState(p)
          const active = path.startsWith(`/projects/${p.id}`)
          return (
            <li key={p.id}>
              <Link
                to="/projects/$projectId"
                params={{ projectId: p.id }}
                search={{}}
                title={`${p.name} · ${state.label}`}
                className={cn(
                  'flex h-[30px] items-center gap-2 rounded-[7px] px-2 text-[13px] transition-colors',
                  active ? 'bg-accent text-accent-fg' : 'text-fg hover:bg-surface-3/70',
                )}
              >
                <span
                  aria-hidden
                  className={cn(
                    'flex size-[18px] shrink-0 items-center justify-center rounded-[5px] text-[10px] font-semibold',
                    active ? 'bg-accent-fg/15 text-accent-fg' : 'bg-surface-3 text-fg-muted',
                  )}
                >
                  {p.name.slice(0, 1).toUpperCase()}
                </span>
                <span className="min-w-0 flex-1 truncate">{p.name}</span>
                {!state.quiet && <StatusDot info={state} className="size-[7px] [&>span]:size-[7px]" />}
                <span className="sr-only">{state.label}</span>
              </Link>
            </li>
          )
        })}
        {projects.data?.length === 0 && (
          <li className="px-2 py-1 text-[12px] text-fg-subtle">No projects yet</li>
        )}
      </ul>

      <div className="border-t border-border px-2.5 py-2">
        <SidebarLink to="/nodes" active={path.startsWith('/nodes')} icon={<Server />}>
          <span className="flex-1">Servers</span>
          {offline > 0 && (
            <StatusDot info={{ label: 'Offline', tone: 'danger', busy: false }} className="size-[7px] [&>span]:size-[7px]" />
          )}
        </SidebarLink>
        {isOwner && (
          <SidebarLink to="/settings" active={path.startsWith('/settings')} icon={<Settings />}>
            Settings
          </SidebarLink>
        )}
        <AccountMenu onShortcuts={onShortcuts} />
      </div>
    </nav>
  )
}

function SidebarLink({
  to,
  active,
  icon,
  children,
}: {
  to: '/' | '/nodes' | '/settings'
  active: boolean
  icon: ReactNode
  children: ReactNode
}) {
  return (
    <Link
      to={to}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'flex h-[30px] items-center gap-2 rounded-[7px] px-2 text-[13px] transition-colors [&>svg]:size-4',
        active ? 'bg-accent text-accent-fg [&>svg]:text-accent-fg' : 'text-fg hover:bg-surface-3/70 [&>svg]:text-fg-muted',
      )}
    >
      {icon}
      {children}
    </Link>
  )
}

const themeIcons: Record<ThemePreference, typeof Sun> = { dark: Moon, light: Sun, system: Monitor }
const themeNames: Record<ThemePreference, string> = { light: 'Light', dark: 'Dark', system: 'Automatic' }

export function AccountMenu({ onShortcuts, compact }: { onShortcuts: () => void; compact?: boolean }) {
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
          compact ? 'size-10 justify-center rounded-full hover:bg-surface-2' : 'mt-1 h-10 w-full rounded-[8px] px-2 hover:bg-surface-3/70',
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
      <MenuContent side={compact ? 'right' : 'top'} align={compact ? 'end' : 'start'} className="min-w-56">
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
