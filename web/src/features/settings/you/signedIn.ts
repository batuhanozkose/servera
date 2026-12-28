import { relativeTime } from '@/lib/format'
import type { AccountSecurity, Device } from '@/lib/types'

/** A place the account is signed in: a browser, or the Servera app on a phone, a tablet or a Mac. */
export interface SignedIn {
  id: string
  via: 'browser' | 'app'
  name: string
  shape: 'laptop' | 'tablet' | 'phone'
  current: boolean
  lastSeen: string | null
  /** What tells it from another one like it, a line each. */
  facts: string[]
  /** What the browser calls itself, in full. */
  raw?: string
}

const BROWSERS: Array<[RegExp, string]> = [
  [/Edg(e|A|iOS)?\//, 'Edge'],
  [/OPR\/|Opera/, 'Opera'],
  [/SamsungBrowser\//, 'Samsung Internet'],
  [/Firefox\/|FxiOS\//, 'Firefox'],
  [/Chrome\/|CriOS\//, 'Chrome'],
  [/Safari\//, 'Safari'],
]

const SYSTEMS: Array<[RegExp, string]> = [
  [/iPhone/, 'iPhone'],
  [/iPad/, 'iPad'],
  [/Android/, 'Android'],
  [/Macintosh|Mac OS X/, 'Mac'],
  [/Windows/, 'Windows'],
  [/CrOS/, 'ChromeOS'],
  [/Linux/, 'Linux'],
]

/** "Safari on Mac", from what a browser calls itself; a program by its own name ("curl"). */
export function browserName(ua: string): string {
  const browser = BROWSERS.find(([re]) => re.test(ua))?.[1]
  const system = SYSTEMS.find(([re]) => re.test(ua))?.[1]
  if (browser) return system ? `${browser} on ${system}` : browser
  return /^[A-Za-z][\w.-]*(?=\/)/.exec(ua)?.[0].replace(/^Mozilla$/, '') || 'Unknown browser'
}

const browserShape = (ua: string): SignedIn['shape'] => (/iPad|Android(?!.*Mobile)/.test(ua) ? 'tablet' : /iPhone|Android/.test(ua) ? 'phone' : 'laptop')
/** An app is paired with its device's model: "iPhone 17 Pro", "iPad Air", "MacBook Pro", "iMac"; "samsung SM-X710" on Android. */
const appShape = (model: string): SignedIn['shape'] => (/^(Mac|iMac)/.test(model) ? 'laptop' : /^iPad|\b(Tablet|Pad|SM-[TX]\d)/i.test(model) ? 'tablet' : 'phone')

/** Everywhere the account is signed in: this browser first, then by when each was last used. */
export function signedIn(sessions: AccountSecurity['sessions'], devices: Device[]): SignedIn[] {
  const browsers = sessions.map(
    (s): SignedIn => ({
      id: s.id,
      via: 'browser',
      name: browserName(s.userAgent),
      shape: browserShape(s.userAgent),
      current: s.current,
      lastSeen: s.lastSeenAt,
      facts: [s.ip, `Signed in ${relativeTime(s.createdAt)}`].filter(Boolean),
      raw: s.userAgent || undefined,
    }),
  )
  const apps = devices.map(
    (d): SignedIn => ({
      id: d.id,
      via: 'app',
      name: `Servera on ${d.name}`,
      shape: appShape(d.model ?? ''),
      current: false,
      lastSeen: d.lastUsedAt,
      facts: [d.model, `Connected ${relativeTime(d.createdAt)}`, d.notifications ? 'Gets notifications' : ''].filter(Boolean),
    }),
  )
  return [...browsers, ...apps].sort((a, b) => Number(b.current) - Number(a.current) || (b.lastSeen ?? '').localeCompare(a.lastSeen ?? ''))
}
