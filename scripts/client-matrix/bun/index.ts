// Typical Bun clients at their defaults (see ../README.md).
import { SQL, RedisClient } from 'bun'
import postgres from 'postgres'
import Redis from 'ioredis'

const { DATABASE_URL, REDIS_URL, MYSQL_URL, MARIADB_URL } = process.env as Record<string, string>
const prefix = process.env.PREFIX ?? '' // a second instance's clients, told apart
const out = (c: string, ok: boolean, e?: unknown) =>
  console.log(JSON.stringify({ c: prefix + c, t: Date.now(), ok, e: e ? String((e as Error).message ?? e).slice(0, 200) : undefined }))
const timeout = <T>(p: Promise<T>) => Promise.race([p, new Promise<T>((_, no) => setTimeout(() => no(new Error('timeout')), 2000))])
const loop = (name: string, fn: () => Promise<unknown>) => {
  ;(async () => {
    for (;;) {
      try {
        await timeout(fn())
        out(name, true)
      } catch (e) {
        out(name, false, e)
      }
      await Bun.sleep(250)
    }
  })()
}
process.on('unhandledRejection', (e) => out('bun-unhandled', false, e))

const db = new SQL(DATABASE_URL)
loop('bun-sql', () => db`select 1`)

const sql = postgres(DATABASE_URL)
loop('bun-postgresjs', () => sql`select 1`)

for (const [kind, url] of [['mysql', MYSQL_URL], ['mariadb', MARIADB_URL]] as const) {
  if (!url) continue
  const my = new SQL(url)
  loop(`bun-sql-${kind}`, () => my`select 1`)
}

const rc = new RedisClient(REDIS_URL)
loop('bun-redis', () => rc.send('PING', []))

const io = new Redis(REDIS_URL)
io.on('error', () => {})
loop('bun-ioredis', () => io.ping())
