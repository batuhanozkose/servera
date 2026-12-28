import { expect, test } from 'vitest'
import { browserName, signedIn } from './signedIn'

const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Safari/605.1.15'
const iphone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Mobile/15E148 Safari/604.1'
const edge = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0'

test('a browser is named by what it is and what it runs on', () => {
  expect(browserName(mac)).toBe('Safari on Mac')
  expect(browserName(iphone)).toBe('Safari on iPhone')
  expect(browserName(edge)).toBe('Edge on Windows')
  expect(browserName('Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 CriOS/143.0 Mobile/15E148 Safari/604.1')).toBe('Chrome on iPhone')
  expect(browserName('Mozilla/5.0 (Linux; Android 16; Pixel 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36')).toBe('Chrome on Android')
  expect(browserName('Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0')).toBe('Firefox on Linux')
  expect(browserName('curl/8.9.1')).toBe('curl')
  expect(browserName('Mozilla/5.0')).toBe('Unknown browser')
  expect(browserName('')).toBe('Unknown browser')
})

test('this browser leads, then browsers and apps by last use, those never used last', () => {
  const session = (id: string, userAgent: string, lastSeenAt: string, current = false) => ({ id, userAgent, lastSeenAt, current, createdAt: lastSeenAt, ip: '203.0.113.7' })
  const app = (id: string, model: string, lastUsedAt: string | null) => ({ id, name: id, model, lastUsedAt, createdAt: '2026-12-01T00:00:00Z', expiresAt: null, notifications: false })
  const list = signedIn(
    [session('phone', iphone, '2026-12-20T00:00:00Z'), session('here', mac, '2026-12-01T00:00:00Z', true)],
    [app('New Mac', 'MacBook Pro', null), app('Alex’s iPhone', 'iPhone 17 Pro', '2026-12-21T00:00:00Z'), app('Couch', 'iPad Air', '2026-12-19T00:00:00Z'), app('Kitchen', 'samsung SM-X710', '2026-12-18T00:00:00Z'), app('Pocket', 'Google Pixel 10', '2026-12-17T00:00:00Z')],
  )
  expect(list.map((x) => x.name)).toEqual(['Safari on Mac', 'Servera on Alex’s iPhone', 'Safari on iPhone', 'Servera on Couch', 'Servera on Kitchen', 'Servera on Pocket', 'Servera on New Mac'])
  expect(list.map((x) => x.shape)).toEqual(['laptop', 'phone', 'phone', 'tablet', 'tablet', 'phone', 'laptop'])
})
