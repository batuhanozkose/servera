package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/secretbox"
)

// Read-only queries against real databases, the oldest and the newest release of each engine that
// people run (ADR 0119). It needs Docker and is skipped without it:
//
//	SERVERA_TEST_DOCKER=docker go test ./internal/server -run TestReadOnlyOnRealDatabases -v
//
// SERVERA_TEST_DOCKER is the command that runs Docker, words separated by spaces.
func TestReadOnlyOnRealDatabases(t *testing.T) {
	docker := strings.Fields(os.Getenv("SERVERA_TEST_DOCKER"))
	if len(docker) == 0 {
		t.Skip("SERVERA_TEST_DOCKER is not set")
	}
	for _, image := range []string{"postgres:14", "postgres:18", "mysql:8.0", "mysql:9.7", "mariadb:10.6", "mariadb:12.3",
		"mongo:6", "mongo:8", "redis:7.2", "redis:8.2-alpine", "valkey/valkey:7.2", "valkey/valkey-bundle:9-alpine"} {
		t.Run(image, func(t *testing.T) {
			t.Parallel()
			d := newDockerDatabase(t, docker, image)
			switch d.t.engine {
			case "postgres":
				d.postgres(t)
			case "mysql":
				d.mysql(t)
			case "mongo":
				d.mongo(t)
			default:
				d.redis(t)
			}
		})
	}
}

// dockerDatabase is a database in a container of its own, behind an agent that does nothing but run
// commands in it.
type dockerDatabase struct {
	s      *Server
	t      *dbTarget
	docker []string
	name   string
	env    []string // set over the container's own
}

func newDockerDatabase(t *testing.T, docker []string, image string) *dockerDatabase {
	t.Helper()
	kind, _, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	node := uuid.New()
	box, err := secretbox.FromBase64(secretbox.GenerateKey())
	if err != nil {
		t.Fatal(err)
	}
	d := &dockerDatabase{docker: docker, name: "ro-test-" + regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(image, "-"),
		s: &Server{log: slog.New(slog.DiscardHandler), store: &Store{box: box}}}
	d.s.hub = newHub(d.s)
	template := map[string]string{"valkey-bundle": "valkey"}[kind]
	d.t = &dbTarget{sv: Service{ID: uuid.New(), Slug: "db", Name: "db", Kind: "database", Template: cmp.Or(template, kind)},
		env: Environment{ID: uuid.New()}, dep: Deployment{ID: uuid.New(), NodeID: &node, Status: StatusActive}}
	d.t.engine = engineOf(d.t.sv.Template)

	args := []string{"run", "-d", "--name", d.name}
	for _, v := range map[string][]string{
		"postgres": {"POSTGRES_USER=app", "POSTGRES_PASSWORD=secret", "POSTGRES_DB=app"},
		"mysql":    {"MYSQL_ROOT_PASSWORD=secret", "MYSQL_DATABASE=app"},
		"mongo":    {"MONGO_INITDB_ROOT_USERNAME=mongo", "MONGO_INITDB_ROOT_PASSWORD=secret"},
		"redis":    {"REDIS_PASSWORD=secret"},
	}[d.t.engine] {
		args = append(args, "-e", v)
	}
	args = append(args, image)
	if kind == "postgres" {
		args = append(args, "-c", "shared_preload_libraries=pg_stat_statements")
	}
	if kind == "valkey-bundle" {
		args = append(args, "bundle-docker-entrypoint.sh")
	}
	if d.t.engine == "redis" {
		args = append(args, map[string]string{"redis": "redis-server", "valkey": "valkey-server"}[d.t.sv.Template], "--requirepass", "secret")
	}
	d.run(t, "", "rm", "-f", d.name)
	t.Cleanup(func() { d.run(t, "", "rm", "-f", "-v", d.name) })
	if res := d.run(t, "", args...); res.ExitCode != 0 {
		t.Fatalf("start %s: %s", image, res.Stderr)
	}
	fakeAgent(t, d.s, node, func(kind string, payload json.RawMessage) (any, error) {
		var req protocol.ExecCaptureRequest
		if err := json.Unmarshal(payload, &req); err != nil || kind != protocol.RequestExecCapture {
			return nil, errors.New("not a command")
		}
		args := []string{"exec", "-i"}
		for k, v := range req.Env {
			args = append(args, "-e", k+"="+v)
		}
		for _, v := range d.env {
			args = append(args, "-e", v)
		}
		return d.run(t, req.Stdin, append(append(args, d.name), req.Cmd...)...), nil
	})
	// The images start a server to prepare the data, and then the one that stays.
	ready := map[string]string{"postgres": "select 1", "mysql": "select 1", "mongo": "db.stats()", "redis": "PING"}[d.t.engine]
	for well, deadline := 0, time.Now().Add(3*time.Minute); well < 3; time.Sleep(time.Second) {
		if _, err := d.query(t, ready, true); err == nil {
			well++
		} else if well = 0; time.Now().After(deadline) {
			t.Fatalf("%s does not answer: %v", image, err)
		}
	}
	return d
}

func (d *dockerDatabase) run(t *testing.T, stdin string, args ...string) *protocol.ExecCaptureResult {
	cmd := exec.Command(d.docker[0], append(d.docker[1:len(d.docker):len(d.docker)], args...)...)
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errb
	err := cmd.Run()
	if err != nil && cmd.ProcessState == nil {
		t.Errorf("%v: %v", args, err)
	}
	return &protocol.ExecCaptureResult{Stdout: out.String(), Stderr: errb.String(), ExitCode: cmd.ProcessState.ExitCode()}
}

// query is a query's answer in one line: the rows' values, or JSON.
func (d *dockerDatabase) query(t *testing.T, q string, write bool) (string, error) {
	line := func(rs *ResultSet, err error) (string, error) {
		if err != nil {
			return "", err
		}
		var b []string
		for _, row := range rs.Rows {
			for _, v := range row {
				if v == nil {
					b = append(b, "NULL")
				} else {
					b = append(b, *v)
				}
			}
		}
		return strings.Join(b, " "), nil
	}
	ctx := t.Context()
	switch d.t.engine {
	case "postgres":
		return line(d.s.pgQuery(ctx, d.t, q, write))
	case "mysql":
		return line(d.s.myQuery(ctx, d.t, q, write))
	case "mongo":
		r, err := d.s.mongoQuery(ctx, d.t, "shop", q, write)
		if err != nil {
			return "", err
		}
		var b bytes.Buffer
		err = json.Compact(&b, r.Result)
		return b.String(), err
	}
	r, err := d.s.redisCommand(ctx, d.t, q, write)
	if err != nil {
		return "", err
	}
	return string(r.Reply) + r.Text, nil
}

func (d *dockerDatabase) writes(t *testing.T, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if _, err := d.query(t, q, true); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// reads are queries that run read-only, with what they give; "" where that is the database's own.
func (d *dockerDatabase) reads(t *testing.T, want map[string]string) {
	t.Helper()
	for q, answer := range want {
		if got, err := d.query(t, q, false); err != nil || answer != "" && got != answer {
			t.Errorf("%s: %q %v, want %q", q, got, err, answer)
		}
	}
}

// refuses are queries that need Allow Writes, and say so.
func (d *dockerDatabase) refuses(t *testing.T, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if got, err := d.query(t, q, false); err == nil || !strings.Contains(err.Error(), "turn on Allow Writes") {
			t.Errorf("%s: %q %v", q, got, err)
		}
	}
}

// limited is what the database itself says of queries that no check has seen.
func (d *dockerDatabase) limited(t *testing.T, run func(t *dbTarget, q string) error, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if err := d.s.asReader(t.Context(), d.t, func(as *dbTarget) error { return run(as, q) }); err == nil {
			t.Errorf("the login may run %s", q)
		}
	}
}

func (d *dockerDatabase) noFile(t *testing.T, path string) {
	t.Helper()
	if d.run(t, "", "exec", d.name, "ls", path).ExitCode == 0 {
		t.Errorf("%s was written", path)
	}
}

func (d *dockerDatabase) postgres(t *testing.T) {
	d.writes(t, "create schema shop; create table shop.orders (id int primary key, total numeric, note text); insert into shop.orders values (1, 9.5, 'a'), (2, 3, null)",
		"alter table shop.orders enable row level security", "alter role app set search_path = shop, public", "create sequence shop.numbers",
		"create view shop.large as select * from shop.orders where total > 5", "revoke connect on database app from public",
		"create function shop.twice(n int) returns int language sql as 'select n * 2'",
		"create function shop.adds() returns int language sql security definer as 'insert into shop.orders values (9) returning id'",
		"create extension pg_stat_statements; create extension dblink", "create table shop.lines (order_id int references shop.orders)",
		"alter role app set timezone = 'Europe/Istanbul'; alter role app in database app set app.tenant = 'a b'; alter role app set log_statement = 'none'")
	d.reads(t, map[string]string{
		"select timestamptz '2026-01-01 22:30Z', current_setting('app.tenant'), current_setting('statement_timeout')": "2026-01-02 01:30:00+03 a b 30s",
		"select ';', $$ ; $$ /* ; */ -- ;":                      ";  ; ",
		"select 1 as a$$; select 2 as b$$":                      "2",
		"explain select ';'":                                    "",
		"select conname from pg_constraint where contype = 'f'": "lines_order_id_fkey",
		"select constraint_name from information_schema.key_column_usage where table_name = 'lines'":           "lines_order_id_fkey",
		"select column_name, column_default from information_schema.columns where table_name = 'large'":        "id NULL total NULL note NULL",
		"select pg_get_viewdef('large'::regclass) like '%WHERE%'":                                              "t",
		"select * from orders order by id":                                                                     "1 9.5 a 2 3 NULL",
		"select o.id, l.total from orders o left join large l using (id)":                                      "1 9.5 2 NULL",
		"with x as (select max(id) m from orders) select m from x":                                             "2",
		"select id, sum(total) over (order by id) from orders":                                                 "1 9.5 2 12.5",
		"select 1; select twice(21)":                                                                           "42",
		`select 'it''s \ :su' || E'\t' || $$ ; $$ -- the end`:                                                  "it's \\ :su\t ; ",
		"select count(*) from information_schema.tables where table_schema = 'shop' and table_name = 'orders'": "1",
		"table large":          "1 9.5 a",
		"values (1), (2)":      "1 2",
		"show search_path":     "shop, public",
		"show max_connections": "100",
		"explain (analyze, buffers) select * from orders":                 "",
		"select pid, query from pg_stat_activity where query is not null": "",
		"select name, setting from pg_settings":                           "",
		"select relname, n_live_tup from pg_stat_user_tables":             "",
		"select * from pg_locks":                                          "",
		"select pg_size_pretty(pg_total_relation_size('orders'))":         "",
	})
	// What the MCP tools and the CLI ask.
	tools, err := os.ReadFile("../cli/mcp_database.go")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile("(?s)`\\s*(SELECT .*?)`").FindAllStringSubmatch(string(tools), -1)
	if len(found) < 6 {
		t.Fatalf("%d queries of the tools", len(found))
	}
	for _, q := range found {
		if _, err := d.query(t, q[1], false); err != nil {
			t.Errorf("%s: %v", q[1], err)
		}
	}
	refused := []string{"select pg_read_file('/etc/passwd')", "select pg_ls_dir('/')", "select * from pg_stat_file('/etc/passwd')", "select lo_import('/etc/passwd')",
		"select pg_reload_conf()", "select pg_stat_reset()", "select pg_switch_wal()", "show data_directory",
		"select set_config('role', 'app', false)", "select set_config('session_authorization', 'app', false)", "select set_config('log_statement', 'all', false)",
		"select adds()", "with x as (delete from orders returning id) select * from x", "select nextval('numbers')", "select * from orders for update",
		"select * from information_schema.table_constraints", "select view_definition from information_schema.views", "explain update orders set total = 1", "explain delete from orders",
		"with x as (delete from orders where note = ';' returning id) select * from x"}
	d.refuses(t, append(refused, "delete from orders", "copy orders to '/tmp/orders'", "do $$ begin end $$")...)
	d.limited(t, func(as *dbTarget, q string) error {
		_, _, err := d.s.pgRun(t.Context(), as, q+";\n", 10*time.Second)
		return err
	},
		"delete from shop.orders", "copy shop.orders to '/tmp/orders'", "copy shop.orders to program 'cat'", "create table shop.x (i int)", "set role app",
		"begin read write; insert into shop.orders values (7)", "alter role servera_reader superuser", "drop table shop.orders",
		"select dblink_exec('host=127.0.0.1 user=app dbname=app', 'delete from shop.orders')")
	// A command of psql is text to the server, whatever its settings say of a backslash.
	if _, err := d.query(t, `select set_config('standard_conforming_strings', 'off', false); select 'a\'' \! touch /tmp/made ; '`, false); err == nil {
		t.Error("it ran")
	}
	d.noFile(t, "/tmp/made")
	// A statement is one when PostgreSQL says so.
	if _, err := d.query(t, `select set_config('standard_conforming_strings', 'off', false); select 'a\'' ; commit; begin read write; create table made (i int); commit; --'`, false); err == nil || !strings.Contains(err.Error(), "more than one statement") {
		t.Errorf("more than one statement: %v", err)
	}
	d.limited(t, func(as *dbTarget, q string) error {
		_, _, err := d.s.pgRun(t.Context(), as, "begin read only;\n"+pgOne(q)+pgWhole(q), 10*time.Second)
		return err
	}, "select 1; commit; begin read write; create table made (i int); commit", "select 1; select 2", "commit;")
	d.reads(t, map[string]string{"select count(*) from pg_class where relname = 'made'": "0"})
	// Another session hears nothing of a read-only query.
	d.reads(t, map[string]string{"select pg_notify('news', 'x')": ""})
	// The login is made again when it is gone, and in a database another one was copied into.
	d.writes(t, "revoke connect on database app from servera_reader; drop role servera_reader")
	d.reads(t, map[string]string{"select count(*) from orders": "2"})
	// Rights somebody took from it come back.
	d.writes(t, "revoke pg_read_all_data from servera_reader")
	l := d.s.readers.at(d.t)
	l.made = l.made.Add(-2 * time.Minute)
	d.reads(t, map[string]string{"select count(*) from shop.orders": "2"})
	// Where PostgreSQL asks for a password, too.
	d.run(t, "", "exec", d.name, "sh", "-c", `f=$(psql -U app -Atc 'show hba_file') && sed -i -E 's/^(host .*)trust$/\1scram-sha-256/' "$f" && psql -U app -c 'select pg_reload_conf()'`)
	d.writes(t, "alter role servera_reader password 'another'")
	d.reads(t, map[string]string{"select count(*) from orders": "2"})
	if _, err := d.query(t, "select 1;\nselect id,\n  nme from orders", false); err == nil || err.Error() != "column \"nme\" does not exist\nLINE 2:   nme from orders" {
		t.Errorf("what PostgreSQL says: %v", err)
	}
	if _, err := d.query(t, "select ';',\n  nme from orders", false); err == nil || err.Error() != "column \"nme\" does not exist\nLINE 2:   nme from orders" {
		t.Errorf("what PostgreSQL says of a statement it looked at first: %v", err)
	}
	// A database in another encoding takes and gives the bytes it did before.
	d.writes(t, "create database old encoding 'LATIN1' locale 'C' template template0")
	d.env = []string{"POSTGRES_DB=old"}
	d.writes(t, "create table names (n text); insert into names values ('é')")
	d.reads(t, map[string]string{"select n from names where n = 'é'": "é", "select 1 -- 漢": "1"})
	d.env = nil
	if n, err := d.query(t, "select count(*) from pg_stat_statements where query like '%Rd1-%'", true); err != nil || n != "0" {
		t.Errorf("the login's password is in the statistics: %s %v", n, err)
	}
	log := d.run(t, "", "logs", d.name)
	if !strings.Contains(log.Stdout+log.Stderr, `password authentication failed for user "servera_reader"`) {
		t.Error("no password was asked for")
	}
	if strings.Contains(log.Stdout+log.Stderr, "Rd1-") {
		t.Error("the login's password is in the log")
	}
}

func (d *dockerDatabase) mysql(t *testing.T) {
	d.writes(t, "create table orders (id int primary key, total decimal(5,2), note text); insert into orders values (1, 9.5, 'a'), (2, 3, null)",
		"create function twice(n int) returns int deterministic return n * 2", "create view large as select id, twice(id) as two from orders where total > 5",
		"create database other", "create table other.t (i int)", "insert into other.t values (7)",
		"create trigger t before insert on orders for each row set new.total = 1")
	d.reads(t, map[string]string{
		`select 'a;b', "it\'s", 'é' -- ;`:      "a;b it's é",
		"select 1;\nselect ';' as `delimiter`": ";",
		"show replica status":                  "",
		"select constraint_name from information_schema.table_constraints where table_name = 'orders' and table_schema = 'app'": "PRIMARY",
		"select table_name from information_schema.views where table_schema = 'app' and view_definition like '%twice%'":         "large",
		"select * from orders order by id":                                          "1 9.50 a 2 3.00 NULL",
		"select o.id, l.two, i from orders o join large l using (id), other.t":      "1 2 7",
		"with x as (select max(id) m from orders) select m from x":                  "2",
		"select id, sum(total) over (order by id) from orders":                      "1 9.50 2 12.50",
		"select 1; select 'into outfile' /* load_file( */ -- end":                   "into outfile",
		"(select 1) union (select 2)":                                               "1 2",
		"select count(*) from information_schema.tables where table_schema = 'app'": "2",
		"show tables":                                     "large orders",
		"show create table orders":                        "",
		"show create view large":                          "",
		"show index from orders":                          "",
		"show table status":                               "",
		"show full processlist":                           "",
		"show global status":                              "",
		"show variables like 'max_%'":                     "",
		"show engine innodb status":                       "",
		"show grants":                                     "",
		"describe orders":                                 "",
		"explain select * from large":                     "",
		"select user, host from mysql.user":               "",
		"select * from information_schema.innodb_trx":     "",
		"select * from sys.schema_table_statistics":       "",
		"select * from sys.processlist":                   "",
		"select @@version, @@max_connections, database()": "",
	})
	refused := []string{"select * from orders into outfile '/tmp/orders'", "select 1 into/* */\n  dumpfile '/tmp/orders'", "table orders into outfile '/tmp/orders'",
		"select /*! 1 */ 1", "select 1 /*M! into outfile '/tmp/orders' */", "select load_file('/etc/passwd')", "select load_file /**/ ('/etc/passwd')",
		"select twice(2)", "select * from orders for update", "show triggers", "show events", "select * from information_schema.triggers", "explain update orders set id = 1", "delete from orders", "set global max_connections = 5",
		"with x as (select 1 as i) delete from orders where id in (select i from x)"}
	if strings.HasPrefix(d.t.sv.Template, "mariadb") {
		refused = refused[:len(refused)-1] // a syntax error there
		refused = append(refused[:2], refused[3:]...)
	}
	d.refuses(t, refused...)
	d.limited(t, func(as *dbTarget, q string) error {
		_, _, err := d.s.myRun(t.Context(), as, q+";\n", 10*time.Second)
		return err
	},
		"select * from orders into outfile '/tmp/orders'", "select 1 into dumpfile '/tmp/orders'", "load data infile '/etc/passwd' into table orders",
		"delete from orders", "create table x (i int)", "drop table orders", "set global max_connections = 5", "select twice(2)",
		"create user x identified by 'Rd1-xxxxxxxxxxxx'", "set password for root = 'x'", "grant select on *.* to root")
	if err := d.s.asReader(t.Context(), d.t, func(as *dbTarget) error {
		sets, _, err := d.s.myRun(t.Context(), as, "select load_file('/etc/passwd') as f;\n", 10*time.Second)
		if err == nil && sets[0].Rows[0][0] != nil {
			t.Error("the login reads files")
		}
		return err
	}); err != nil {
		t.Error(err)
	}
	d.noFile(t, "/tmp/orders")
	// A statement is one when the server says so, whatever a backslash is to it.
	d.writes(t, "set global sql_mode = concat(@@global.sql_mode, ',NO_BACKSLASH_ESCAPES')")
	for _, q := range []string{`select 'a\' ; commit; start transaction read write; select get_lock('made', 0); commit; -- '`,
		`select "a\" ; commit; start transaction read write; select get_lock('made', 0); commit; -- "`} {
		if got, err := d.query(t, q, false); err == nil || !strings.Contains(err.Error(), "SQL syntax") {
			t.Errorf("%s: %q %v", q, got, err)
		}
	}
	d.writes(t, "set global sql_mode = replace(@@global.sql_mode, 'NO_BACKSLASH_ESCAPES', '')")
	if _, err := d.query(t, "select ';',\n  nme from orders", false); err == nil || !strings.HasPrefix(err.Error(), "Unknown column 'nme' in ") {
		t.Errorf("what the server says: %v", err)
	}
	d.writes(t, "drop user 'servera_reader'@'127.0.0.1', 'servera_reader'@'localhost'")
	d.reads(t, map[string]string{"select count(*) from orders": "2"})
}

func (d *dockerDatabase) mongo(t *testing.T) {
	d.writes(t, `db.orders.insertMany([{ _id: 1, n: 1, s: "a/b" }, { _id: 2, n: 2 }])`)
	d.reads(t, map[string]string{
		`db.orders.find({}, { n: 1 }).sort({ _id: -1 }) // newest`:                 `[{"_id":2,"n":2},{"_id":1,"n":1}]`,
		`db.orders.find({ s: /[/]b$/ }).toArray()`:                                 `[{"_id":1,"n":1,"s":"a/b"}]`,
		`db.orders.aggregate([{ $group: { _id: null, n: { $sum: "$n" } } }])`:      `[{"_id":null,"n":3}]`,
		`db.orders.find({ $where: "this.n > 1" })`:                                 `[{"_id":2,"n":2}]`,
		`db.getCollectionNames()`:                                                  `["orders"]`,
		`db.orders.getIndexes()`:                                                   "",
		`db.orders.stats()`:                                                        "",
		`db.stats()`:                                                               "",
		`db.orders.find({ n: 1 }).explain("executionStats")`:                       "",
		`db.getSiblingDB("admin").aggregate([{ $currentOp: { allUsers: true } }])`: "",
		`db.orders.find({ s: "$out" })`:                                            `[]`,
		`db.getCollection("orders").distinct("n")`:                                 `[1,2]`,
		"db.orders.find({ // one\r n: process.exit()\n _id: 1 }, { n: 1 })":        `[{"_id":1,"n":1}]`, // a comment is what it was read as
	})
	d.refuses(t, `db.orders.insertOne({ n: 3 })`, `db.orders.aggregate([{ $out: "copy" }])`, `db.orders.aggregate([{ "$out": "copy" }])`, `db.orders.aggregate([{ $match: {}, ["$out"]: "copy" }])`,
		`db.orders.aggregate([{ "\u0024out": "copy" }])`, `db.orders.aggregate([{ "\x24merge": { into: "copy" } }])`, `db.getSiblingDB("admin").getCollection("system.users").find()`,
		`db.orders.find({ a: /[/']/, b: process.exit(), c: "'" })`)
	d.limited(t, func(as *dbTarget, q string) error {
		var out any
		_, err := d.s.mongoRun(t.Context(), as, "shop", q, 10*time.Second, &out)
		return err
	},
		`db.orders.insertOne({ n: 3 })`, `db.orders.deleteMany({})`, `db.orders.drop()`, `db.orders.createIndex({ n: 1 })`, `db.orders.aggregate([{ $merge: "copy" }]).toArray()`,
		`db.adminCommand({ shutdown: 1 })`, `db.adminCommand({ setParameter: 1, logLevel: 1 })`, `db.getSiblingDB("admin").createUser({ user: "x", pwd: "x", roles: ["root"] })`)
	page, err := d.s.mongoDocuments(t.Context(), d.t, mongoQuery{Database: "shop", Collection: "orders", Filter: "{ n: 1 } // one"})
	if err != nil || page.Total != 1 || len(page.Documents) != 1 {
		t.Errorf("documents: %+v %v", page, err)
	}
	if _, err := d.s.mongoDocuments(t.Context(), d.t, mongoQuery{Database: "shop", Collection: "orders", Filter: `{ n: db.orders.aggregate([{ "\u0024out": "copy" }]).toArray() }`}); err == nil {
		t.Error("a filter wrote")
	}
	// One document is read as a page of them is, and a name with a sign that means something in an address
	// is still that name.
	if doc, err := d.s.mongoDocument(t.Context(), d.t, "shop", "orders", "1"); err != nil || strings.Join(strings.Fields(string(doc.RawMessage)), "") != `{"_id":1,"n":1,"s":"a/b"}` {
		t.Errorf("a document: %s %v", doc.RawMessage, err)
	}
	if doc, err := d.s.mongoDocument(t.Context(), d.t, "admin", "system.users", `"admin.root"`); err == nil {
		t.Errorf("a user's document: %s", doc.RawMessage)
	}
	var name string
	if _, err := d.s.mongoRun(t.Context(), d.t, "a#b&c%25", "db.getName()", 10*time.Second, &name); err != nil || name != "a#b&c%25" {
		t.Errorf("the database's name: %q %v", name, err)
	}
	d.writes(t, `db.getSiblingDB("admin").dropUser("servera_reader")`)
	d.reads(t, map[string]string{`db.getCollectionNames()`: `["orders"]`, `db.orders.countDocuments()`: `2`})
}

func (d *dockerDatabase) redis(t *testing.T) {
	d.writes(t, "SET user:1 Ada", "HSET session:9 user 1", "RPUSH list a b")
	d.reads(t, map[string]string{
		"GET user:1": `"Ada"`, "HGETALL session:9": "", "LRANGE list 0 -1": `["a","b"]`, "SCAN 0 MATCH user:*": "", "TTL user:1": "-1", "DBSIZE": "3",
		"OBJECT ENCODING user:1": "", "MEMORY USAGE user:1": "", "MEMORY STATS": "", "INFO memory": "", "PING": `"PONG"`, "TIME": "", "COMMAND COUNT": "",
		"PUBSUB CHANNELS": "[]", "CLIENT ID": "", "XINFO HELP": "", "EVAL_RO \"return redis.call('GET', KEYS[1])\" 1 user:1": `"Ada"`, "TYPE list": `"list"`,
	})
	d.refuses(t, "SET user:1 x", "DEL user:1", "FLUSHALL", "PUBLISH news x", "SPUBLISH news x", "CONFIG SET maxmemory 1", "CONFIG GET requirepass", "CLIENT KILL TYPE normal",
		"MEMORY PURGE", "SCRIPT FLUSH", "EVAL \"return 1\" 0", "ACL LIST", "DEBUG SLEEP 0", "SORT list ALPHA STORE x", "MULTI", "SHUTDOWN", "GETDEL user:1", "FUNCTION FLUSH", "SAVE")
	if _, err := d.query(t, `EVAL_RO "return redis.call('SET', 'user:1', 'x')" 0`, false); err == nil {
		t.Error("a read-only script wrote")
	}
	d.reads(t, map[string]string{"GET user:1": `"Ada"`, "DBSIZE": "3"})
	if d.t.sv.Template == "valkey" && strings.Contains(d.name, "bundle") {
		d.writes(t, `JSON.SET doc $ {\"a\":1}`)
		d.reads(t, map[string]string{"JSON.GET doc": ""})
		d.refuses(t, `JSON.SET doc $ 1`, "BF.ADD b x")
	}
}
