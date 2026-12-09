# Client matrix

Long-running clients in several runtimes, each with the most common Postgres and Redis libraries
at their default settings, as a typical app would use them. Every client runs one query
(`select 1` / `PING`) every 250 ms with a 2 s timeout and prints one JSON line per attempt:

    {"c": "node-pg", "t": 1765269000000, "ok": false, "e": "connect ECONNREFUSED 10.129.0.2:5432"}

`scripts/client-matrix-test.sh` runs them on a project's private network while it redeploys,
restarts and rebuilds the databases, and fails when a client does not recover on its own.

| Runtime | Postgres | Redis |
| --- | --- | --- |
| Node 22 | `pg` (Pool), `postgres` (postgres.js) | `ioredis`, `redis` (node-redis) |
| Bun | `Bun.SQL`, `postgres` (postgres.js) | `Bun.RedisClient`, `ioredis` |
| Python 3.13 | `psycopg_pool`, SQLAlchemy | `redis-py` |
| Go | `pgxpool`, `database/sql` with pgx | `go-redis` |
| Java 21 | JDBC with HikariCP | Jedis (`JedisPooled`) |
| nginx | `stream` proxy to Postgres, used by Go's pgx | `stream` proxy to Redis, used by go-redis |

nginx resolves an upstream name once, when it starts, and keeps the address: it stands for every
client that caches an address for the life of the process.
