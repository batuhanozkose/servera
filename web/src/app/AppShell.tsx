import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useNavigate } from '@tanstack/react-router'
import { Keyboard, LogOut, Monitor, Moon, Sun } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'
import { meQuery } from '@/lib/queries'
import { useTheme, type ThemePreference } from '@/lib/theme'
import { HeaderSlotContext, type HeaderSlots } from './headerSlotContext'
import { ShortcutsDialog } from './ShortcutsDialog'
import { Logo } from './Logo'

const themeIcons: Record<ThemePreference, typeof Sun> = { dark: Moon, light: Sun, system: Monitor }

export function AppShell() {
  const [slots, setSlots] = useState<HeaderSlots>({ left: null, right: null })
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const me = useQuery(meQuery)
  const isOwner = me.data?.workspaces.some((w) => w.role === 'owner') ?? false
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

  return (
    <HeaderSlotContext.Provider value={slots}>
      <div className="flex h-full min-w-[960px] flex-col">
        <a
          href="#main"
          className="sr-only z-50 rounded-md bg-accent px-3 py-2 text-accent-fg focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
        >
          Skip to content
        </a>
        <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border bg-bg px-3">
          <Link to="/" className="flex items-center gap-2 rounded-md px-1 py-1" aria-label="Servera home">
            <Logo />
          </Link>
          <div
            ref={leftRef}
            className="flex min-w-0 flex-1 items-center gap-1"
          />
          <div ref={rightRef} className="flex items-center gap-2" />
          <nav aria-label="Main" className="flex items-center gap-0.5 border-l border-border pl-2">
            <NavLink to="/">Projects</NavLink>
            <NavLink to="/nodes">Nodes</NavLink>
            {isOwner && <NavLink to="/settings">Settings</NavLink>}
          </nav>
          <div className="flex items-center gap-1">
            <IconButton label="Keyboard shortcuts (?)" onClick={() => setShortcutsOpen(true)}>
              <Keyboard className="size-4" />
            </IconButton>
            <ThemeMenu />
            <UserMenu />
          </div>
        </header>
        <main id="main" className="relative min-h-0 flex-1">
          <Outlet />
        </main>
      </div>
      <ShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
    </HeaderSlotContext.Provider>
  )
}

function NavLink({ to, children }: { to: '/' | '/nodes' | '/settings'; children: React.ReactNode }) {
  return (
    <Link
      to={to}
      activeOptions={{ exact: to === '/' }}
      className={cn('rounded-md px-2.5 py-1.5 text-[13px] font-medium text-fg-muted transition-colors hover:text-fg')}
      activeProps={{ className: '!text-fg bg-surface-2' }}
    >
      {children}
    </Link>
  )
}

function ThemeMenu() {
  const { preference, setPreference } = useTheme()
  const Icon = themeIcons[preference]
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label="Theme" tooltip={false}>
          <Icon className="size-4" />
        </IconButton>
      </MenuTrigger>
      <MenuContent>
        <MenuLabel>Theme</MenuLabel>
        {(['dark', 'light', 'system'] as const).map((t) => {
          const I = themeIcons[t]
          return (
            <MenuItem key={t} icon={<I />} onSelect={() => setPreference(t)}>
              <span className="flex-1 capitalize">{t}</span>
              {preference === t && <span className="text-accent-text">•</span>}
            </MenuItem>
          )
        })}
      </MenuContent>
    </MenuRoot>
  )
}

function UserMenu() {
  const { data } = useQuery(meQuery)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const initials = (data?.user.name || data?.user.email || '?')
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase())
    .join('')
  return (
    <MenuRoot>
      <MenuTrigger
        aria-label="Account"
        className="ml-1 inline-flex size-7 items-center justify-center rounded-full bg-accent-soft text-[11px] font-semibold text-accent-text"
      >
        {initials}
      </MenuTrigger>
      <MenuContent className="min-w-56">
        <div className="px-2 py-1.5">
          <p className="truncate text-[13px] font-medium">{data?.user.name || 'Account'}</p>
          <p className="truncate text-xs text-fg-muted">{data?.user.email}</p>
        </div>
        <MenuSeparator />
        <MenuItem
          icon={<LogOut />}
          onSelect={() => {
            void api.logout().finally(() => {
              qc.clear()
              void navigate({ to: '/login', search: { redirect: undefined } })
            })
          }}
        >
          Log out
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}
