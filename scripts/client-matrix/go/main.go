// Typical Go clients at their defaults (see ../README.md), and the same clients through nginx,
// which resolves the database's name once when it starts.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

var mu sync.Mutex

func out(c string, err error) {
	line := map[string]any{"c": c, "t": time.Now().UnixMilli(), "ok": err == nil}
	if err != nil {
		e := err.Error()
		if len(e) > 200 {
			e = e[:200]
		}
		line["e"] = e
	}
	b, _ := json.Marshal(line)
	mu.Lock()
	fmt.Println(string(b))
	mu.Unlock()
}

func loop(name string, fn func(ctx context.Context) error) {
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out(name, fn(ctx))
			cancel()
			time.Sleep(250 * time.Millisecond)
		}
	}()
}

// viaNginx points a URL at nginx's port for it.
func viaNginx(raw, port string) string {
	u, _ := url.Parse(raw)
	u.Host = os.Getenv("NGINX_HOST") + ":" + port
	return u.String()
}

func main() {
	db, rd := os.Getenv("DATABASE_URL"), os.Getenv("REDIS_URL")
	ctx := context.Background()
	if os.Getenv("ONLY_DNS") != "" {
		watchNames()
		select {}
	}

	pool, err := pgxpool.New(ctx, db)
	if err != nil {
		panic(err)
	}
	loop("go-pgxpool", func(ctx context.Context) error { _, err := pool.Exec(ctx, "select 1"); return err })

	std, err := sql.Open("pgx", db)
	if err != nil {
		panic(err)
	}
	loop("go-database-sql", func(ctx context.Context) error { _, err := std.ExecContext(ctx, "select 1"); return err })

	for _, kind := range []string{"mysql", "mariadb"} {
		if raw := os.Getenv(strings.ToUpper(kind) + "_URL"); raw != "" {
			my, err := sql.Open("mysql", mysqlDSN(raw, ""))
			if err != nil {
				panic(err)
			}
			loop("go-mysql-"+kind, func(ctx context.Context) error { _, err := my.ExecContext(ctx, "select 1"); return err })
			if os.Getenv("NGINX_HOST") != "" {
				port := map[string]string{"mysql": "3306", "mariadb": "3307"}[kind]
				nm, _ := sql.Open("mysql", mysqlDSN(raw, os.Getenv("NGINX_HOST")+":"+port))
				loop("nginx-"+kind, func(ctx context.Context) error { _, err := nm.ExecContext(ctx, "select 1"); return err })
			}
		}
	}

	opt, err := redis.ParseURL(rd)
	if err != nil {
		panic(err)
	}
	r := redis.NewClient(opt)
	loop("go-redis", func(ctx context.Context) error { return r.Ping(ctx).Err() })

	watchNames()

	if os.Getenv("NGINX_HOST") != "" {
		np, err := pgxpool.New(ctx, viaNginx(db, "5432"))
		if err != nil {
			panic(err)
		}
		loop("nginx-pg", func(ctx context.Context) error { _, err := np.Exec(ctx, "select 1"); return err })
		nopt, _ := redis.ParseURL(viaNginx(rd, "6379"))
		nr := redis.NewClient(nopt)
		loop("nginx-redis", func(ctx context.Context) error { return nr.Ping(ctx).Err() })
	}
	select {}
}

// watchNames resolves every name of DNS_NAMES every 50 ms, straight from the network's DNS (Go's
// own resolver, no cache): a name must never fail to resolve. A resolver that caches the failure
// (c-ares in Bun and Envoy, systemd-resolved, nginx's resolver) keeps it for the negative TTL the
// upstream DNS sends, up to an hour on real servers; Docker Desktop's upstream sends none, so the
// libraries alone would not show it there.
func watchNames() {
	for _, name := range strings.Fields(os.Getenv("DNS_NAMES")) {
		name := name
		r := &net.Resolver{PreferGo: true}
		go func() {
			for {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				_, err := r.LookupHost(ctx, name)
				cancel()
				out("dns-"+strings.SplitN(name, ".", 2)[0], err)
				time.Sleep(50 * time.Millisecond)
			}
		}()
	}
}

// mysqlDSN turns mysql://user:pass@host:port/db into the driver's form, optionally at another host.
func mysqlDSN(raw, host string) string {
	u, _ := url.Parse(raw)
	cfg := mysql.NewConfig()
	cfg.User = u.User.Username()
	cfg.Passwd, _ = u.User.Password()
	cfg.Net, cfg.Addr = "tcp", u.Host
	if host != "" {
		cfg.Addr = host
	}
	cfg.DBName = strings.TrimPrefix(u.Path, "/")
	cfg.Timeout = 2 * time.Second
	return cfg.FormatDSN()
}
