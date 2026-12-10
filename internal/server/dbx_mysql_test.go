package server

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseMySQLXML(t *testing.T) {
	out := `<?xml version="1.0"?>

<resultset statement="select * from t" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <row>
	<field name="id">1</field>
	<field name="name">a	b</field>
	<field name="note" xsi:nil="true" />
	<field name="b">` + "\x00\xff" + `</field>
  </row>

  <row>
	<field name="id">2</field>
	<field name="name">NULL</field>
	<field name="note">line1
line2 &lt;&amp;&gt;</field>
	<field name="b"></field>
  </row>
</resultset>
<?xml version="1.0"?>

<resultset statement="select * from t where 1=0" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"></resultset>
`
	sets, err := parseMySQLXML(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 2 || sets[0].Statement != "select * from t" || len(sets[1].Rows) != 0 {
		t.Fatalf("sets: %+v", sets)
	}
	if !reflect.DeepEqual(sets[0].Columns, []string{"id", "name", "note", "b"}) {
		t.Fatalf("columns %v", sets[0].Columns)
	}
	r0, r1 := sets[0].Rows[0], sets[0].Rows[1]
	if *r0[1] != "a\tb" || r0[2] != nil || *r0[3] != "��" {
		t.Fatalf("row 0: %q %v %q", *r0[1], r0[2], *r0[3])
	}
	if *r1[1] != "NULL" || *r1[2] != "line1\nline2 <&>" || r1[3] == nil || *r1[3] != "" {
		t.Fatalf("row 1: %q %q", *r1[1], *r1[2])
	}
}

func TestSplitMySQL(t *testing.T) {
	stmts, exec := splitMySQL("select 'a;b', \"c\\\";d\", `e;f`; -- x;y\n# z;\nselect 2 /* ; */;\n;")
	if exec || len(stmts) != 2 || stripMySQLComments(stmts[1]) != "select 2 /* ; */" {
		t.Fatalf("%q exec=%v", stmts, exec)
	}
	if _, exec := splitMySQL("/*!50000 delete from t */"); !exec {
		t.Fatal("an executable comment was not noticed")
	}
	if stmts, _ := splitMySQL("select 'it\\'s; fine'"); len(stmts) != 1 {
		t.Fatalf("a backslash-escaped quote split the statement: %q", stmts)
	}
}

func TestMyReadOnly(t *testing.T) {
	for _, ok := range []string{"select 1", "  (select 1) union (select 2)", "with x as (select 1) select * from x", "show tables", "explain select 1", "desc t", "-- c\nselect 1"} {
		if kw := myReadOnly([]string{ok}); kw != "" {
			t.Errorf("%q refused: %s", ok, kw)
		}
	}
	for st, want := range map[string]string{"delete from t": "DELETE", "create table x(i int)": "CREATE", "select * from t into outfile '/tmp/x'": "SELECT … INTO OUTFILE", "set autocommit=1": "SET", "call p()": "CALL"} {
		if kw := myReadOnly([]string{st}); kw != want {
			t.Errorf("%q: got %q, want %q", st, kw, want)
		}
	}
}

func TestMySQLError(t *testing.T) {
	err := mysqlError("--------------\ncreate table x\n--------------\n\nERROR 1792 (25006) at line 4: Cannot execute statement in a READ ONLY transaction\n")
	me, ok := asMyError(err)
	if !ok || me.Code != 1792 || me.Line != 4 || me.Message != "Cannot execute statement in a READ ONLY transaction" {
		t.Fatalf("%v", err)
	}
	if err := mysqlError("mysql: [Warning] Using a password on the command line interface can be insecure.\nsomething broke"); err.Error() != "something broke" {
		t.Fatalf("%v", err)
	}
}

func TestMyLit(t *testing.T) {
	if got := myLit("a'b\\"); got != "_utf8mb4 X'6127625c'" {
		t.Fatal(got)
	}
	if myLit("") != "''" || myIdent("we`ird") != "`we``ird`" {
		t.Fatal("empty literal or identifier")
	}
}

func TestMongoReadOnly(t *testing.T) {
	for _, ok := range []string{`db.users.find({ name: "insertOne(" })`, `db.users.aggregate([{ $match: { a: 1 } }])`, `db.users.countDocuments()`, `db.getCollectionNames()`, `{ createdAt: { $gt: new Date() } }`} {
		if kw := mongoReadOnlyRefused(ok); kw != "" {
			t.Errorf("%q refused: %s", ok, kw)
		}
	}
	for code, want := range map[string]string{`db.users.insertOne({})`: "insertOne", `db.users.aggregate([{ $out: "x" }])`: "$out", `db.dropDatabase()`: "dropDatabase", `db.users.updateMany({}, { $set: { a: 1 } })`: "updateMany", `db.runCommand({ drop: "x" })`: "runCommand"} {
		if kw := mongoReadOnlyRefused(code); kw != want {
			t.Errorf("%q: got %q, want %q", code, kw, want)
		}
	}
}

func TestSplitCollection(t *testing.T) {
	if d, c, err := splitCollection("app.users.archive"); err != nil || d != "app" || c != "users.archive" {
		t.Fatalf("%s %s %v", d, c, err)
	}
	for _, bad := range []string{"app", "a/b.c", ".c", "app."} {
		if _, _, err := splitCollection(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// U+2028 may stay as it is: JavaScript string literals take it since ES2019.
	in := "a\"\u2028\\"
	var back string
	if err := json.Unmarshal([]byte(jsLit(in)), &back); err != nil || back != in {
		t.Fatalf("%q %v", back, err)
	}
}
