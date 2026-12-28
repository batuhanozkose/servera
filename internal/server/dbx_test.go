package server

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMongoPageDocumentJSON(t *testing.T) {
	const document = `{"_id":{"$oid":"123"},"number":9007199254740993}`
	const encoded = `{"documents":[` + document + `],"total":1,"exact":true}`
	var page MongoPage
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Documents) != 1 || string(page.Documents[0].RawMessage) != document {
		t.Fatalf("decoded documents = %q, want %s", page.Documents, document)
	}
	got, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != encoded {
		t.Errorf("encoded page = %s, want %s", got, encoded)
	}
}

func TestSplitSQL(t *testing.T) {
	got := splitSQL(`select 1; select 'a;b' as "x;y"; -- comment; here
select $$ body; $$ ; /* block; */ select $tag$ x;y $tag$;
;  ; -- only a comment`)
	want := []string{"select 1", `select 'a;b' as "x;y"`, "-- comment; here\nselect $$ body; $$", "/* block; */ select $tag$ x;y $tag$"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if got := splitSQL("select 'it''s; fine'"); len(got) != 1 {
		t.Errorf("doubled quote: %q", got)
	}
	if got := splitSQL("select $1;"); !reflect.DeepEqual(got, []string{"select $1"}) {
		t.Errorf("positional parameter is not a dollar quote: %q", got)
	}
	// A statement wrapped in leading and trailing block comments must not be dropped as comment-only.
	if got := splitSQL("/* note */ SELECT 1 /* end */"); !reflect.DeepEqual(got, []string{"/* note */ SELECT 1 /* end */"}) {
		t.Errorf("wrapped in block comments: %q", got)
	}
	// PostgreSQL nested block comments: semicolons inside the outer comment must not split the statement.
	if got := splitSQL("/* outer /* inner */ ; still comment */ SELECT 1"); !reflect.DeepEqual(got, []string{"/* outer /* inner */ ; still comment */ SELECT 1"}) {
		t.Errorf("nested block comment: %q", got)
	}
	// readOnlyRefused must see past nested block comments.
	if kw := readOnlyRefused(splitSQL("/* outer /* inner */ */ COMMIT")); kw != "COMMIT" {
		t.Errorf("readOnlyRefused nested comment: got %q, want COMMIT", kw)
	}
	// Edge cases: /*/ is not a closed comment, and an unclosed nested comment consumes the rest.
	if got := splitSQL("/*/ SELECT 1"); len(got) != 0 {
		t.Errorf("unclosed /*/ comment: got %q, want empty", got)
	}
	if got := splitSQL("/* outer /* inner */ SELECT 1"); len(got) != 0 {
		t.Errorf("unclosed nested comment: got %q, want empty", got)
	}
}

func TestParseCSV(t *testing.T) {
	out := "id,name,note\n1,Ada,\"has, comma\"\n2," + pgNull + ",\"\"\n"
	rs, err := parseCSV(out, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rs.Columns, []string{"id", "name", "note"}) || len(rs.Rows) != 2 {
		t.Fatalf("got %+v", rs)
	}
	if rs.Rows[1][1] != nil || rs.Rows[1][2] == nil || *rs.Rows[1][2] != "" {
		t.Errorf("NULL and empty string must differ: %v %v", rs.Rows[1][1], rs.Rows[1][2])
	}
	if rs, _ := parseCSV("UPDATE 3\n", 0); rs.Status != "UPDATE 3" || len(rs.Columns) != 0 {
		t.Errorf("command tag: %+v", rs)
	}
	rs, _ = parseCSV("note\nHello\n\n\"two\n\nparts\"\n\n", 0)
	var notes []string
	for _, r := range rs.Rows {
		notes = append(notes, *r[0])
	}
	if !reflect.DeepEqual(notes, []string{"Hello", "", "two\n\nparts", ""}) {
		t.Errorf("a column with empty strings: %q", notes)
	}
	long := strings.Repeat("é", 30)
	rs, _ = parseCSV("v\n"+long+"\n", 10)
	if len([]rune(*rs.Rows[0][0])) != 10 || !reflect.DeepEqual(rs.Cut, [][2]int{{0, 0}}) {
		t.Errorf("cut: %+v", rs)
	}
}

func TestSections(t *testing.T) {
	got := sections("@@count\n3\n@@rows\npatch\n\"@@ -1,2 +1,2 @@\n+a\"\nends in a space \n\n")
	if got["count"] != "3\n" || got["rows"] != "patch\n\"@@ -1,2 +1,2 @@\n+a\"\nends in a space \n\n" {
		t.Errorf("got %q", got)
	}
}

func TestPsqlError(t *testing.T) {
	got := psqlError("psql:<stdin>:9: ERROR:  relation \"nope\" does not exist\nLINE 1: select * from nope\n                      ^\n")
	if !strings.HasPrefix(got, `relation "nope" does not exist`) || strings.Contains(got, "<stdin>") {
		t.Errorf("got %q", got)
	}
}

func TestSplitArgs(t *testing.T) {
	got, err := splitArgs(`SET "user:1 name" 'it''s' a\ b "x\"y"`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"SET", "user:1 name", "its", "a b", `x"y`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if _, err := splitArgs(`GET "open`); err == nil {
		t.Error("an unclosed quote is refused")
	}
}

func TestRedisValue(t *testing.T) {
	text := redisValue(hex.EncodeToString([]byte(`{"ok":true}`)), true)
	if text.Kind != "text" || text.Text == nil || *text.Text != `{"ok":true}` {
		t.Errorf("text: %+v", text)
	}
	png := redisValue(hex.EncodeToString([]byte("\x89PNG\r\n\x1a\nrest")), true)
	if png.Kind != "image" || png.Mime != "image/png" || png.Base64 == "" || png.Text != nil {
		t.Errorf("png: %+v", png)
	}
	if p := redisValue(hex.EncodeToString([]byte("\x89PNG\r\n\x1a\nrest")), false); p.Base64 != "" {
		t.Error("a list preview carries no image bytes")
	}
	bin := redisValue(hex.EncodeToString([]byte{0, 1, 2, 0xff}), true)
	if bin.Kind != "binary" || bin.Bytes != 4 {
		t.Errorf("binary: %+v", bin)
	}
}

func TestPGFindings(t *testing.T) {
	h := &PGHealth{MaxConnections: 100, Preload: "pg_stat_statements", StatementsInstalled: true}
	h.Cache.Hit, h.Cache.Read = 999_000, 1_000 // 99.9%
	if f := pgFindings(h); len(f) != 1 || f[0].Level != "good" {
		t.Errorf("a healthy database: %+v", f)
	}
	h.Cache.Hit, h.Cache.Read = 180_000, 20_000 // 90%
	h.Connections.Total, h.Connections.IdleInTransaction = 85, 1
	h.Tables = append(h.Tables, struct {
		Schema      string  `json:"schema"`
		Name        string  `json:"name"`
		Rows        int64   `json:"rows"`
		Dead        int64   `json:"dead"`
		Bytes       int64   `json:"bytes"`
		DataBytes   int64   `json:"dataBytes"`
		IndexBytes  int64   `json:"indexBytes"`
		SeqScans    int64   `json:"seqScans"`
		IdxScans    int64   `json:"idxScans"`
		LastVacuum  *string `json:"lastVacuum"`
		LastAnalyze *string `json:"lastAnalyze"`
	}{Name: "events", Rows: 10_000, Dead: 5_000})
	h.StatementsInstalled = false
	var titles []string
	for _, f := range pgFindings(h) {
		titles = append(titles, f.Level+": "+f.Title)
	}
	want := []string{
		"warning: 1 connection is idle in a transaction",
		"warning: 85 of 100 connections in use",
		"warning: 1 table needs a vacuum",
		"warning: 90.0% of reads come from memory",
		"info: Query statistics are off",
	}
	if !reflect.DeepEqual(titles, want) {
		t.Errorf("got %q", titles)
	}
}

func TestRedisFindings(t *testing.T) {
	h := &RedisHealth{Info: parseRedisInfo("# Memory\r\nused_memory:950\r\nmaxmemory:1000\r\nmaxmemory_policy:noeviction\r\n# Stats\r\nkeyspace_hits:6001\r\nkeyspace_misses:4000\r\nrejected_connections:0\r\n# Persistence\r\nrdb_last_bgsave_status:err\r\n")}
	var titles []string
	for _, f := range redisFindings(h) {
		titles = append(titles, f.Level+": "+f.Title)
	}
	want := []string{"critical: The last snapshot failed", "warning: Memory is 95% full", "info: 60.0% of key reads find the key"}
	if !reflect.DeepEqual(titles, want) {
		t.Errorf("got %q", titles)
	}
}

func TestScanSQLMeta(t *testing.T) {
	for sql, want := range map[string]bool{
		`select 1`:                          false,
		`select '\'`:                        false, // a backslash inside a standard string
		`select 'a' \! id`:                  true,
		"select 1;\n\\! id":                 true,
		`select E'it\'s' \! id --'`:         true, // E-strings take backslash escapes
		`select E'it\'s ok'`:                false,
		`select $$ \! id $$`:                false,
		`select 1 -- \! id`:                 false,
		`select "a\b" from t`:               false,
		`select 1 /* \! id */`:              false,
		`select x FROM t WHERE nameE'\'' x`: false, // not an E-string: nameE is an identifier
	} {
		if _, got, _ := scanSQL(sql); got != want {
			t.Errorf("%q: meta %v, want %v", sql, got, want)
		}
	}
}

// Where a statement ends is where PostgreSQL ends it.
func TestScanSQLTokens(t *testing.T) {
	for sql, want := range map[string]int{
		"select 1 as a$$ ; select 2 as b$$":        2, // a dollar inside a name
		"select $a$ ; $a$, $$ ; $$":                1,
		"select $$a$$$$ ; $$":                      1,
		"select $é$ ' $é$ ; select ';'":            2,
		"select 1 -- one\r; select 2":              2,
		"select 1 -- one ; \n; select 2":           2,
		`select e'\' ; ' ; select 'e\' ; select 3`: 3,
		`select "a;b", U&"\0061;", 'it''s;'`:       1,
	} {
		if got, _, open := scanSQL(sql); len(got) != want || open >= 0 {
			t.Errorf("%q: %q, open %d", sql, got, open)
		}
	}
	if got := strings.Join(pgWords(`Select E'x' "A b", $$t$$ -- c`+"\n+ é1"), " "); got != `select "a b" , + é1` {
		t.Error(got)
	}
}

func TestReadOnlyRefused(t *testing.T) {
	for sql, want := range map[string]string{
		"select 1":                             "",
		"commit; delete from users":            "COMMIT",
		"select 1; -- x\nEND":                  "END",
		"/* hi */ set transaction read write":  "SET",
		"copy t to program 'id'":               "COPY",
		"with x as (select 1) select * from x": "",
		"select 'commit'":                      "",
		// Only reading statements: DO and CALL could reach COPY … TO PROGRAM.
		"DO $$BEGIN EXECUTE 'COPY (SELECT 1) TO PROGRAM ''id'''; END$$": "DO",
		"call p()":                    "CALL",
		"insert into t values (1)":    "INSERT",
		"(select 1) union (select 2)": "",
		"explain analyze select 1":    "",
		"show search_path; table t":   "",
		"select/**/1":                 "",
		"explain (analyze, format json) update t set a = 1":     "EXPLAIN UPDATE",
		"explain verbose delete from t":                         "EXPLAIN DELETE",
		"explain with x as (select 1) select * from \"update\"": "",
	} {
		if got := readOnlyRefused(splitSQL(sql)); got != want {
			t.Errorf("%q: %q, want %q", sql, got, want)
		}
	}
}

// psql stops reading a line at a zero byte, so a quote after it would not close (dbRows takes its filters
// and its table from the URL, which decode does not see). Such a script never leaves the control plane:
// this server has no hub to send it with.
func TestZeroByteInAScript(t *testing.T) {
	s := &Server{}
	db := &dbTarget{engine: "postgres"}
	where, err := rowsQuery{Filters: []rowFilter{{Column: "id", Op: "eq", Value: "\n\\! id\n\x00"}}}.where([]pgColumn{{Name: "id"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.pgRun(t.Context(), db, "select 1"+where+";\n", time.Second); !errors.Is(err, errZeroByte) {
		t.Errorf("a filter with a zero byte: %v", err)
	}
	if _, err := s.pgRows(t.Context(), db, rowsQuery{Schema: "public", Name: "t\x00"}); !errors.Is(err, errZeroByte) {
		t.Errorf("a table with a zero byte: %v", err)
	}
}

func TestRowsOrder(t *testing.T) {
	columns := []string{"id", "status", "total"}
	for _, c := range []struct {
		name string
		q    rowsQuery
		pk   []string
		want string
	}{
		{"by the key when nothing is asked", rowsQuery{}, []string{"id"}, ` order by "id"`},
		{"the key settles equal values", rowsQuery{Sort: "status"}, []string{"id"}, ` order by "status", "id"`},
		{"downwards, without NULL first", rowsQuery{Sort: "total", Desc: true}, []string{"id"}, ` order by "total" desc nulls last, "id"`},
		{"the key itself once", rowsQuery{Sort: "id", Desc: true}, []string{"id"}, ` order by "id" desc nulls last`},
		{"a table without a key", rowsQuery{Sort: "status"}, nil, ` order by "status"`},
		{"a table without a key, unsorted", rowsQuery{}, nil, ``},
	} {
		got, err := c.q.order(columns, c.pk, pgIdent, " desc nulls last")
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, err := (rowsQuery{Sort: "nope"}).order(columns, nil, pgIdent, ""); err == nil {
		t.Error("a column the table does not have was taken")
	}
}

func TestRedisRefusal(t *testing.T) {
	for out, want := range map[string]string{
		`error:"WRONGTYPE Operation against a key holding the wrong kind of value"`: "WRONGTYPE Operation against a key holding the wrong kind of value",
		`error:"ERR unknown command 'SETT', with args beginning with: 'a' "`:        "ERR unknown command 'SETT', with args beginning with: 'a' ",
		"(error) NOAUTH Authentication required.":                                   "NOAUTH Authentication required.",
		"ERR max number of clients reached":                                         "ERR max number of clients reached",
		// Answers, not refusals: a value that reads like one is quoted.
		`"error:\"no\""`:                   "",
		`"ERR hello"`:                      "",
		`[1,error:"ERR inner","x"]`:        "",
		"# Server\r\nredis_version:8.2.13": "",
		"error: not from the server":       "",
		"":                                 "",
	} {
		if got := redisRefusal(out); got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
}

func TestPerSecond(t *testing.T) {
	for v, want := range map[float64]string{0: "0/s", 0.02: "<0.1/s", 0.5: "0.5/s", 2: "2/s", 9.84: "9.8/s", 12.4: "12/s", 1530: "1530/s"} {
		if got := perSecond(v); got != want {
			t.Errorf("%v: got %q, want %q", v, got, want)
		}
	}
}

func TestRedisWords(t *testing.T) {
	for said, want := range map[string]string{
		"ERR a key with this name exists":                                                                                  "a key with this name exists",
		"OOM command not allowed when used memory > 'maxmemory'.":                                                          "command not allowed when used memory > 'maxmemory'.",
		"(error) LOADING Valkey is loading the dataset in memory":                                                          "Valkey is loading the dataset in memory",
		"exec /bin/sh: argument list too long":                                                                             "exec /bin/sh: argument list too long",
		"ERR value is no integer script: " + strings.Repeat("6d", 20) + ", on @user_script:1.":                             "value is no integer",
		"ERR Error running script (call to f_" + strings.Repeat("6d", 20) + "): @user_script:4: -READONLY You can't write": "You can't write",
	} {
		if got := redisWords(said); got != want {
			t.Errorf("%q: got %q, want %q", said, got, want)
		}
	}
}

func TestRedisEdit(t *testing.T) {
	many := make([]RedisChange, 501)
	for i := range many {
		many[i] = RedisChange{Op: "add", Value: strconv.Itoa(i)}
	}
	for _, c := range []struct {
		kind    string
		changes []RedisChange
		ok      bool
	}{
		{"hash", []RedisChange{{Op: "set", Name: "plan", Value: "pro"}}, true},
		{"list", []RedisChange{{Op: "remove", Name: "3", Was: "x"}, {Op: "add", Value: "y"}}, true},
		{"list", []RedisChange{{Op: "remove", Name: "-1", Was: "x"}}, false},
		{"zset", []RedisChange{{Op: "set", Name: "ada", Value: "-inf"}, {Op: "remove", Name: "ken"}}, true},
		{"zset", []RedisChange{{Op: "add", Name: "ada", Value: "many"}}, false},
		{"zset", []RedisChange{{Op: "add", Name: "ada", Value: "nan"}}, false},
		{"stream", []RedisChange{{Op: "add", Value: "x"}}, false},
		{"set", []RedisChange{{Op: "rename", Name: "x"}}, false},
		{"set", nil, false},
		{"set", many, false},
		{"set", many[1:], true},
	} {
		if _, err := redisEdit(c.kind, c.changes); (err == nil) != c.ok {
			t.Errorf("%s %+v: %v", c.kind, c.changes[:min(len(c.changes), 2)], err)
		}
	}
}

func TestRedisWriteScript(t *testing.T) {
	add := []RedisChange{{Op: "add", Name: "f", Value: "v"}}
	for _, c := range []struct {
		w          RedisWrite
		how, value string
	}{
		{RedisWrite{Op: "set", Key: "61", Value: "x"}, "", "x"},
		{RedisWrite{Op: "create", Key: "61", Value: "x"}, "string 0", "x"},
		{RedisWrite{Op: "create", Key: "61", TTL: 5000, Type: "hash", Changes: add}, "hash 5000", `[{"name":"f","op":"add","value":"v","was":""}]`},
		{RedisWrite{Op: "edit", Key: "61", Type: "hash", Changes: add}, "hash", `[{"name":"f","op":"add","value":"v","was":""}]`},
		{RedisWrite{Op: "expire", Key: "61", TTL: 5000}, "5000", ""},
	} {
		if how, value, err := c.w.script(); how != c.how || value != c.value || err != nil {
			t.Errorf("%+v: got %q %q %v", c.w, how, value, err)
		}
	}
	for _, w := range []RedisWrite{{Op: "set"}, {Op: "set", Key: "user:1"}, {Op: "create", Key: "61", Type: "hash"}, {Op: "create", Key: "61", Type: "stream", Changes: add}, {Op: "rename", Key: "61"}} {
		if _, _, err := w.script(); err == nil {
			t.Errorf("%+v was taken", w)
		}
	}
}

func splitSQL(sql string) []string {
	out, _, _ := scanSQL(sql)
	return out
}

// What is never closed is found before it is sent: in the script around it, Servera's own lines would
// become part of it, and of the database's answer.
func TestNeverClosed(t *testing.T) {
	const quote, comment = "the quote that begins at ", "the comment that begins at "
	for _, c := range []struct{ sql, postgres, mysql string }{
		{"select * from t where s = 'shipped", quote + "'shipped", quote + "'shipped"},
		{"select \"id\n  from t;", quote + "\"id from t;", quote + "\"id from t;"},
		{"select 1 /* x", comment + "/* x", comment + "/* x"},
		{"select 1 /* a /* b */", comment + "/* a /* b */", ""}, // only PostgreSQL's nest
		{"select $$a; b", quote + "$$a; b", ""},
		{"select $x$ a $$ b", quote + "$x$ a $$ b", ""},
		{"select `a", "", quote + "`a"},
		{"select 'it''s', E'it\\'s', \"a\", $$ ' $$ -- it's", "", ""},
		{"select 'it\\'s'", quote + "'", ""},
		{"select 'a'", "", ""},
	} {
		said := func(open int) string {
			if open < 0 {
				return ""
			}
			return strings.TrimSuffix(neverClosed(c.sql, open).Error(), " is never closed")
		}
		_, _, pg := scanSQL(c.sql)
		_, _, my := splitMySQL(c.sql)
		if said(pg) != c.postgres {
			t.Errorf("%q in PostgreSQL: %q, want %q", c.sql, said(pg), c.postgres)
		}
		if said(my) != c.mysql {
			t.Errorf("%q in MySQL: %q, want %q", c.sql, said(my), c.mysql)
		}
	}
}

// Nor does a comment at the end of a statement take in the lines after it.
func TestEnded(t *testing.T) {
	for st, want := range map[string]string{
		"select 1":             "select 1;\n",
		"select 1 -- one":      "select 1 -- one\n;\n",
		"select 1 # one":       "select 1 # one\n;\n",
		"select 1 -- one\n+ 1": "select 1 -- one\n+ 1;\n",
	} {
		if got := ended(st); got != want {
			t.Errorf("%q: %q, want %q", st, got, want)
		}
	}
}

// A refused edit says what each row holds now that is no longer what was read.
func TestRefusedChange(t *testing.T) {
	p := func(s string) *string { return &s }
	changes := []RowChange{
		{Op: "insert"},
		{Op: "update", Values: map[string]*string{"a": p("x")}, Was: map[string]*string{"b": p("1"), "a": nil}},
		{Op: "update", Values: map[string]*string{"a": p("x")}, Was: map[string]*string{"a": p("1")}},
		{Op: "delete"},
	}
	held := map[int][]*string{1: {p("theirs"), p("1"), p("n"), p("y")}, 2: {p("1"), p("y")}}
	err := refusedChange(changes, 2, func(at []int) (map[int][]*string, error) {
		if !slices.Equal(at, []int{1, 2, 3}) {
			t.Errorf("read again: %v", at)
		}
		return held, nil
	})
	var e rowsChanged
	if !errors.As(err, &e) || len(e.Rows) != 2 {
		t.Fatalf("%#v", err)
	}
	if r := e.Rows[0]; r.Change != 1 || r.Gone || len(r.Values) != 1 || *r.Values["a"] != "theirs" {
		t.Errorf("changed: %+v", r)
	}
	if r := e.Rows[1]; r.Change != 3 || !r.Gone {
		t.Errorf("gone: %+v", r)
	}
	// Nothing differs any more, or it cannot be read: only that it was refused.
	held[3], held[1] = []*string{}, []*string{nil, p("1"), p("y"), p("y")}
	if err := refusedChange(changes, 2, func([]int) (map[int][]*string, error) { return held, nil }); errors.As(err, &e) {
		t.Errorf("%#v", err)
	}
}

// The grid reads as the superuser, so it is for the tables that the list has.
func TestSystemSchema(t *testing.T) {
	for engine, names := range map[string]map[string]bool{
		"postgres": {"public": false, "shop": false, "pg_catalog": true, "pg_toast": true, "pg_toast_temp_1": true, "information_schema": true, "Mysql": false},
		"mysql":    {"shop": false, "mysql": true, "MySQL": true, "sys": true, "information_schema": true, "performance_schema": true},
	} {
		for name, want := range names {
			if systemSchema(engine, name) != want {
				t.Errorf("%s %s: want %t", engine, name, want)
			}
		}
	}
}
