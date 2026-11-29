package neonlocal

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/pgwire"
)

func TestDecodeRequestParams(t *testing.T) {
	req, err := decodeRequest([]byte(`{"query":"select $1,$2,$3,$4,$5,$6,$7,$8","params":[null,"a\"b",42,-1.5e3,true,{"k": [1, 2]},[1,null,"x y","q\"t\\z",["n"],{"o":1}],[]]}`))
	if err != nil {
		t.Fatal(err)
	}
	if req.batch || len(req.queries) != 1 {
		t.Fatalf("request = %+v", req)
	}
	want := []string{"<NULL>", `a"b`, "42", "-1.5e3", "true", `{"k":[1,2]}`, `{1,NULL,"x y","q\"t\\z",{"n"},"{\"o\":1}"}`, "{}"}
	var got []string
	for _, p := range req.queries[0].params {
		if p == nil {
			got = append(got, "<NULL>")
		} else {
			got = append(got, *p)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("params\n got %q\nwant %q", got, want)
	}
}

func TestDecodeRequestShapes(t *testing.T) {
	req, err := decodeRequest([]byte(`{"queries":[{"query":"a","params":[]},{"query":"b"}]}`))
	if err != nil || !req.batch || len(req.queries) != 2 || req.queries[1].sql != "b" || len(req.queries[1].params) != 0 {
		t.Fatalf("batch = %+v, %v", req, err)
	}
	if req, err := decodeRequest([]byte(`{"queries":[]}`)); err != nil || !req.batch || len(req.queries) != 0 {
		t.Fatalf("empty batch = %+v, %v", req, err)
	}
	for name, body := range map[string]string{
		"not json":        `nope`,
		"neither":         `{}`,
		"both":            `{"query":"a","queries":[]}`,
		"member no query": `{"queries":[{"params":[]}]}`,
		"params not list": `{"query":"a","params":"x"}`,
		"NUL in string":   `{"query":"a","params":["a\u0000b"]}`,
	} {
		if _, err := decodeRequest([]byte(body)); err == nil {
			t.Errorf("%s: accepted %s", name, body)
		}
	}
}

func TestBatchOptions(t *testing.T) {
	for _, c := range []struct {
		iso, ro, def, begin string
	}{
		{"", "", "", "BEGIN"},
		{"ReadCommitted", "", "", "BEGIN ISOLATION LEVEL READ COMMITTED"},
		{"ReadUncommitted", "false", "", "BEGIN ISOLATION LEVEL READ UNCOMMITTED"},
		{"RepeatableRead", "true", "", "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY"},
		{"Serializable", "true", "true", "BEGIN ISOLATION LEVEL SERIALIZABLE READ ONLY DEFERRABLE"},
		{"", "", "true", "BEGIN DEFERRABLE"},
	} {
		o, err := parseBatchOptions(c.iso, c.ro, c.def)
		if err != nil || o.begin() != c.begin {
			t.Errorf("%+v: %q, %v; want %q", c, o.begin(), err, c.begin)
		}
	}
	for _, c := range [][3]string{{"Snapshot", "", ""}, {"", "yes", ""}, {"", "", "1"}} {
		if _, err := parseBatchOptions(c[0], c[1], c[2]); err == nil {
			t.Errorf("accepted %q", c)
		}
	}
}

func result() *pgwire.Result {
	n := int64(2)
	return &pgwire.Result{
		Tag: "SELECT 2", Command: "SELECT", RowCount: &n,
		Fields: []pgwire.Field{
			{Name: "id", TableOID: 16385, ColumnID: 1, TypeOID: 23, TypeSize: 4, TypeModifier: -1},
			{Name: "name", TypeOID: 25, TypeSize: -1, TypeModifier: -1},
		},
		Rows: [][]*string{{sp("1"), sp("a\"b")}, {sp("2"), nil}},
	}
}

func TestEncodeResultRawArrayMode(t *testing.T) {
	got, err := encodeResult(result(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"command":"SELECT","fields":[` +
		`{"name":"id","dataTypeID":23,"tableID":16385,"columnID":1,"dataTypeSize":4,"dataTypeModifier":-1,"format":"text"},` +
		`{"name":"name","dataTypeID":25,"tableID":0,"columnID":0,"dataTypeSize":-1,"dataTypeModifier":-1,"format":"text"}],` +
		`"rowCount":2,"rows":[["1","a\"b"],["2",null]],"rowAsArray":true}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestEncodeResultObjectModeAndDDL(t *testing.T) {
	got, err := encodeResult(result(), false, false)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Rows       []map[string]any `json:"rows"`
		RowAsArray bool             `json:"rowAsArray"`
	}
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if v.RowAsArray || len(v.Rows) != 2 || v.Rows[0]["id"] != float64(1) || v.Rows[0]["name"] != `a"b` || v.Rows[1]["name"] != nil {
		t.Fatalf("object mode rows = %s", got)
	}
	// DDL: no fields, no rows, rowCount null — the client falls back to len(rows)
	got, err = encodeResult(&pgwire.Result{Tag: "CREATE TABLE", Command: "CREATE"}, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"command":"CREATE","fields":[],"rowCount":null,"rows":[],"rowAsArray":true}` {
		t.Fatalf("DDL result = %s", got)
	}
}

func TestNonRawTypeMapping(t *testing.T) {
	for _, c := range []struct {
		oid  uint32
		in   string
		want string
	}{
		{16, "t", `true`}, {16, "f", `false`},
		{21, "7", `7`}, {23, "-5", `-5`}, {26, "11", `11`},
		{20, "9007199254740993", `"9007199254740993"`}, // int8 stays a string
		{700, "1.5", `1.5`}, {701, "2e+20", `2e+20`}, {701, "NaN", `"NaN"`}, {701, "-Infinity", `"-Infinity"`},
		{114, `{"a": 1}`, `{"a": 1}`}, {3802, `[1, 2]`, `[1, 2]`},
		{25, "x", `"x"`}, {1114, "2026-01-02 03:04:05", `"2026-01-02 03:04:05"`}, {17, `\x00ff`, `"\\x00ff"`}, {1700, "1.10", `"1.10"`},
		{1007, "{1,2,NULL}", `[1,2,null]`},
		{1009, `{a,"b c","q\"t",NULL,"NULL"}`, `["a","b c","q\"t",null,"NULL"]`},
		{1000, "{t,f}", `[true,false]`},
		{1007, "{{1,2},{3,4}}", `[[1,2],[3,4]]`},
		{1007, "{}", `[]`},
		{3807, `{"{\"a\": 1}"}`, `[{"a": 1}]`},
		{1016, "{1,2}", `["1","2"]`},
		{1007, "[0:1]={1,2}", `"[0:1]={1,2}"`}, // dimension decoration: left as text
		{1007, "{1,2", `"{1,2"`},
		{9999, "{1,2}", `"{1,2}"`}, // unknown type
	} {
		got, err := encodeResult(&pgwire.Result{Command: "SELECT", Fields: []pgwire.Field{{Name: "c", TypeOID: c.oid}}, Rows: [][]*string{{&c.in}}}, false, true)
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(string(got), `"rows":[[`)
		cell, _, _ := strings.Cut(rest, `]],"rowAsArray"`)
		if cell != c.want {
			t.Errorf("oid %d %q -> %s, want %s", c.oid, c.in, cell, c.want)
		}
	}
}

func TestEncodeErrorShape(t *testing.T) {
	e := &pgwire.Error{Severity: "ERROR", Code: "23505", Message: `duplicate "key"`, Detail: "Key (id)=(1) already exists.", Schema: "s", Table: "u",
		Constraint: "u_pkey", File: "nbtinsert.c", Line: "666", Routine: "_bt_check_unique", Position: "12"}
	const want = `{"message":"duplicate \"key\"","code":"23505","detail":"Key (id)=(1) already exists.","hint":null,"position":"12","internalPosition":null,` +
		`"internalQuery":null,"severity":"ERROR","where":null,"schema":"s","table":"u","column":null,"dataType":null,"constraint":"u_pkey",` +
		`"file":"nbtinsert.c","line":666,"routine":"_bt_check_unique"}`
	if got := encodeError(e); string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := encodeMessage("nope", true); string(got) != `{"message":"nope","neon:retryable":true}` {
		t.Fatalf("message = %s", got)
	}
}

func TestParseConnString(t *testing.T) {
	s, err := parseConnString("postgres://t12:p%40ss@127.0.0.1:54328/t12_test?sslmode=require&options=-c%20search_path%3Dx&application_name=app&channel_binding=require")
	if err != nil {
		t.Fatal(err)
	}
	if s.User != "t12" || s.Password != "p@ss" || s.Database != "t12_test" || s.Params["options"] != "-c search_path=x" || s.Params["application_name"] != "app" || len(s.Params) != 2 {
		t.Fatalf("spec = %+v", s)
	}
	if s, err := parseConnString("postgresql://u@localhost/"); err != nil || s.Database != "u" {
		t.Fatalf("default database: %+v, %v", s, err)
	}
	for _, bad := range []string{
		"postgres://u:p@ep-cool-123-pooler.eu-central-1.aws.neon.tech/neondb?sslmode=require",
		"postgres://u:p@10.1.2.3/db",
		"postgres://u:p@127.0.0.1.nip.io/db",
		"mysql://u@localhost/db",
		"postgres://localhost/db",
		"not a url",
		"",
	} {
		if _, err := parseConnString(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := parseConnString("postgres://u:p@ep-x.neon.tech/db"); err == nil || !strings.Contains(err.Error(), "T12_TEST_DATABASE_URL") {
		t.Errorf("the refusal should point at the likely mistake: %v", err)
	}
}
