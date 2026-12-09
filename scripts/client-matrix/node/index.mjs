// Typical Node clients at their defaults (see ../README.md).
import pg from 'pg'
import postgres from 'postgres'
import Redis from 'ioredis'
import { createClient } from 'redis'
import mysql from 'mysql2/promise'

const { DATABASE_URL, REDIS_URL, MYSQL_URL, MARIADB_URL } = process.env
const out = (c, ok, e) => console.log(JSON.stringify({ c, t: Date.now(), ok, e: e ? String(e.message ?? e).slice(0, 200) : undefined }))
const timeout = (p) => Promise.race([p, new Promise((_, no) => setTimeout(() => no(new Error('timeout')), 2000))])
const loop = (name, fn) => {
  ;(async () => {
    for (;;) {
      try {
        await timeout(fn())
        out(name, true)
      } catch (e) {
        out(name, false, e)
      }
      await new Promise((r) => setTimeout(r, 250))
    }
  })()
}
process.on('unhandledRejection', (e) => out('node-unhandled', false, e))

const pool = new pg.Pool({ connectionString: DATABASE_URL })
pool.on('error', (e) => out('node-pg', false, `idle client: ${e.message}`)) // as apps do, or Node exits
loop('node-pg', () => pool.query('select 1'))

const sql = postgres(DATABASE_URL)
loop('node-postgresjs', () => sql`select 1`)

const io = new Redis(REDIS_URL)
io.on('error', () => {})
loop('node-ioredis', () => io.ping())

for (const [kind, url] of [['mysql', MYSQL_URL], ['mariadb', MARIADB_URL]]) {
  if (!url) continue
  const pool = mysql.createPool(url)
  loop(`node-mysql2-${kind}`, () => pool.query('select 1'))
}

const nr = createClient({ url: REDIS_URL })
nr.on('error', () => {})
await nr.connect()
loop('node-redis', () => nr.ping())
