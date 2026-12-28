package web_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Compare JSON values, not serialized object order or the Go representation.
// This also catches accidental null lists, string booleans and numeric INTs.
func (s *site) wantData(t *testing.T, id, op, input, expected string) {
	t.Helper()
	_, body := s.send(t, s.request(t, id, op, input), 200)
	var got struct{ Data any }
	var want any
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || !reflect.DeepEqual(got.Data, want) {
		t.Fatalf("%s %s: %.800s, %v; want %s", op, input, body, err, expected)
	}
}

func TestWebTableViews(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	a, b := s.session(t), s.session(t)
	s.sql(t, a, "CREATE TABLE 本 (id INTEGER PRIMARY KEY, 題 TEXT, 貸出 BOOL NOT NULL)", 200)
	const columns = `[{"name":"id","type":"INT","nullable":false,"primaryKey":true},{"name":"題","type":"STRING","nullable":true,"primaryKey":false},{"name":"貸出","type":"BOOL","nullable":false,"primaryKey":false}]`
	const table = `{"name":"本"}`
	const empty = `{"columns":` + columns + `,"rows":[],"total":0}`
	s.wantData(t, b, "table", table, empty)
	s.sql(t, a, "BEGIN", 200)
	s.sql(t, a, "INSERT INTO 本\nVALUES (-9223372036854775808,NULL,true)", 200)
	s.sql(t, a, "INSERT INTO 本 VALUES (9223372036854775807,'NULL',false)", 200)
	s.sql(t, a, "INSERT INTO 本 VALUES (0,'',true)", 200)
	for session, count := range map[string]int{a: 3, b: 0} {
		s.wantData(t, session, "status", "{}", fmt.Sprintf(`{"tables":[{"name":"本","count":%d}],"stats":{"keys":0,"records":"0","obsolete":"0","size":"0","before":"0","after":"0"}}`, count))
	}
	s.wantData(t, b, "table", table, empty)
	s.wantData(t, a, "table", `{"name":"本","offset":1,"limit":1}`, `{"columns":`+columns+`,"rows":[[{"int":"9223372036854775807"},"NULL",false]],"total":3}`)
	s.sql(t, a, "COMMIT", 200)
	s.wantData(t, b, "sql", `{"sql":"SELECT *\nFROM 本"}`, `{"kind":"SELECT","columns":["id","題","貸出"],"affected":0,"total":3,"rows":[[{"int":"-9223372036854775808"},null,true],[{"int":"9223372036854775807"},"NULL",false],[{"int":"0"},"",true]]}`)
	s.wantData(t, b, "table", `{"name":"本","offset":3}`, `{"columns":`+columns+`,"rows":[],"total":3}`)
	s.call(t, b, "table", `{"name":"missing"}`, 422)
}

func TestWebSQLSafety(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	id := s.session(t)
	s.sql(t, id, "CREATE TABLE t (n INT PRIMARY KEY)", 200)
	s.sql(t, id, "INSERT INTO t VALUES(1)", 200)
	_, raw := s.send(t, s.request(t, id, "sql", `{"sql":"SELECT *\nFROM t @invalid"}`), 422)
	var problem struct{ Error struct{ Line, Column int } }
	if err := json.Unmarshal([]byte(raw), &problem); err != nil || problem.Error.Line != 2 || problem.Error.Column != 8 {
		t.Fatalf("syntax error: %s, %v", raw, err)
	}
	s.sql(t, id, "DROP TABLE t; SELECT * FROM t", 422)
	for _, stmt := range []string{"  drop\nTABLE t;", "uPdAtE t SET n=2 WHERE n=1", "delete FROM t WHERE n=1"} {
		if v := s.sql(t, id, stmt, 409); v.Error.Code != "confirm" {
			t.Fatalf("%s: %+v", stmt, v.Error)
		}
	}
	s.wantData(t, id, "sql", `{"sql":"DELETE FROM t WHERE n=1","explain":true}`, `{"kind":"EXPLAIN","affected":0,"total":3,"columns":["plan"],"rows":[["PrimaryKeyLookup(t.n)"],["Filter"],["Delete"]]}`)
	s.sql(t, id, "EXPLAIN UPDATE t SET n=3 WHERE n=1", 200)
	s.sql(t, id, "BEGIN", 200)
	if v := s.call(t, id, "sql", `{"sql":"COMMIT","explain":true}`, 422); !v.Transaction.Active {
		t.Fatal("EXPLAIN ended a transaction")
	}
	s.wantData(t, id, "sql", `{"sql":"UPDATE t SET n=2 WHERE n=1","confirm":true}`, `{"kind":"UPDATE","columns":[],"rows":[],"affected":1,"total":0}`)
	s.wantData(t, id, "sql", `{"sql":"DELETE FROM t WHERE n=2","confirm":true}`, `{"kind":"DELETE","columns":[],"rows":[],"affected":1,"total":0}`)
	s.sql(t, id, "ROLLBACK", 200)
	s.call(t, id, "sql", `{"sql":"DROP TABLE t","confirm":true}`, 200)
	s.call(t, id, "table", `{"name":"t"}`, 422)
}

func TestWebResultLimits(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	id := s.session(t)
	s.sql(t, id, "CREATE TABLE t (v TEXT)", 200)
	rows := make([][]any, 105)
	for i := range rows {
		key := fmt.Sprintf("%03d", i)
		rows[i] = []any{key}
		if err := s.db.Set(key, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.ReplaceRows("t", rows); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		op, body string
		limit    int
	}{
		{"sql", `{"sql":"SELECT * FROM t"}`, 100},
		{"table", `{"name":"t"}`, 25},
	} {
		_, body := s.send(t, s.request(t, id, tc.op, tc.body), 200)
		var out struct {
			Data struct {
				Rows  [][]string
				Total int
			}
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Data.Rows) != tc.limit || out.Data.Total != len(rows) {
			t.Fatalf("%s limit: %d of %d, %v", tc.op, len(out.Data.Rows), out.Data.Total, err)
		}
	}
	s.wantData(t, id, "kv/list", `{"offset":103,"limit":2}`, `{"keys":["103","104"],"total":105}`)
	big := strings.Repeat("x", 1<<20)
	for i := range 5 {
		rows[i] = []any{big}
	}
	if err := s.db.ReplaceRows("t", rows); err != nil {
		t.Fatal(err)
	}
	s.sql(t, id, "SELECT * FROM t", 422)
	s.call(t, id, "table", `{"name":"t"}`, 422)
	s.wantData(t, id, "table", `{"name":"t","schemaOnly":true}`, `{"columns":[{"name":"v","type":"STRING","primaryKey":false,"nullable":true}],"rows":[],"total":105}`)
	s.sql(t, id, "SELECT * FROM t LIMIT 1", 200)
}

func TestWebKeyValueAndCompact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.db")
	s := startSite(t, path, time.Minute)
	id := s.session(t)
	const key = `" 改行\r\n\t/../?&%#\"漢字 "`
	const value = `" \n\u0000<script>alert(1)</script>\r\n "`
	const get = `{"key":` + key + `}`
	s.wantData(t, id, "kv/get", get, `{"found":false,"value":""}`)
	s.call(t, id, "kv/set", `{"key":`+key+`,"value":"","update":true}`, 409)
	s.call(t, id, "kv/set", `{"key":`+key+`,"value":"","create":true}`, 200)
	s.call(t, id, "kv/set", `{"key":`+key+`,"value":"unexpected","create":true}`, 409)
	s.wantData(t, id, "kv/get", get, `{"found":true,"value":""}`)
	s.call(t, id, "kv/set", `{"key":`+key+`,"value":`+value+`,"update":true}`, 200)
	for _, k := range []string{"a", "b", "ba", "c"} {
		s.call(t, id, "kv/set", `{"key":"`+k+`","value":"value"}`, 200)
	}
	s.wantData(t, id, "kv/list", `{"start":"b","end":"ba","search":"b"}`, `{"keys":["b","ba"],"total":2}`)
	s.wantData(t, id, "kv/list", `{"search":"改行\r\n"}`, `{"keys":[`+key+`],"total":1}`)
	s.call(t, id, "kv/delete", get, 409)
	s.call(t, id, "compact", "{}", 409)
	s.wantData(t, id, "kv/get", get, `{"found":true,"value":`+value+`}`)
	_, body := s.send(t, s.request(t, id, "compact", `{"confirm":true}`), 200)
	var out struct {
		Data struct{ Before, After string }
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	stats, err := s.db.Stats()
	if err != nil || stats.BeforeBytes <= stats.AfterBytes || stats.ObsoleteRecords != 0 ||
		out.Data.Before != strconv.FormatInt(stats.BeforeBytes, 10) || out.Data.After != strconv.FormatInt(stats.AfterBytes, 10) {
		t.Fatalf("compaction: %s, %+v, %v", body, stats, err)
	}
	s.stop()
	s = startSite(t, path, time.Minute)
	id = s.session(t)
	s.wantData(t, id, "kv/get", get, `{"found":true,"value":`+value+`}`)
	s.wantData(t, id, "kv/delete", `{"key":`+key+`,"confirm":true}`, `{"found":true}`)
	s.wantData(t, id, "kv/get", get, `{"found":false,"value":""}`)
}

func TestWebRejectedParameters(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	id := s.session(t)
	for _, tc := range []struct{ op, input string }{
		{"status", `{"limit":1}`},
		{"table", `{"name":"t","limit":101}`},
		{"table", `{"name":"t","offset":-1}`},
		{"table", `{"name":"t","limit":"1"}`},
		{"table", `{}`},
		{"sql", `{"sql":"\t \r"}`},
		{"kv/list", `{"limit":0}`},
		{"kv/list", `{"offset":1.5}`},
		{"kv/list", `{"start":"b","end":"a"}`},
		{"kv/get", `{"key":""}`},
		{"kv/set", `{"key":"test"}`},
		{"kv/set", `{"key":"test","value":"","update":true,"create":true}`},
		{"kv/delete", `{"confirm":true}`},
		{"compact", `{"confirm":"true"}`},
	} {
		s.call(t, id, tc.op, tc.input, 400)
	}
	s.call(t, id, "compact", `{"confirm":true}`, 409)
	if err := s.db.Set("bad", "\xff"); err != nil {
		t.Fatal(err)
	}
	s.call(t, id, "kv/get", `{"key":"bad"}`, 422)
	if err := s.db.Set("\xfe", ""); err != nil {
		t.Fatal(err)
	}
	s.call(t, id, "kv/list", "{}", 422)
}

func TestKeyPages(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	id := s.session(t)
	s.wantData(t, id, "kv/list", "{}", `{"keys":[],"total":0}`)
	for _, key := range []string{"本3", "A", "本1", "本2", "a", "本4", "\xff"} {
		if err := s.db.Set(key, ""); err != nil {
			t.Fatal(err)
		}
	}
	// An unrepresentable key counts toward the total, but only fails its own page.
	s.wantData(t, id, "kv/list", `{"limit":2}`, `{"keys":["A","a"],"total":7}`)
	s.call(t, id, "kv/list", `{"offset":6}`, 422)
	s.wantData(t, id, "kv/list", `{"offset":7}`, `{"keys":[],"total":7}`)
	s.wantData(t, id, "kv/list", `{"end":"本1"}`, `{"keys":["A","a","本1"],"total":3}`)
	s.wantData(t, id, "kv/list", `{"start":"本3","limit":2}`, `{"keys":["本3","本4"],"total":3}`)
	s.wantData(t, id, "kv/list", `{"search":"本","start":"a","end":"本3","offset":1,"limit":1}`, `{"keys":["本2"],"total":3}`)
	s.wantData(t, id, "kv/list", `{"search":"x"}`, `{"keys":[],"total":0}`)
	s.call(t, id, "kv/list", `{"offset":-1}`, 400)
	s.call(t, id, "kv/list", `{"limit":101}`, 400)
}

func TestKeyPageSizeLimits(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	id := s.session(t)
	for _, key := range []string{"a", strings.Repeat("<", 1<<20), strings.Repeat("z", 3<<20)} {
		if err := s.db.Set(key, ""); err != nil {
			t.Fatal(err)
		}
	}
	// The single key exceeds the limit only after JSON escaping. All
	// three keys together exceed it even before escaping.
	for _, limit := range []string{"1", "3"} {
		v := s.call(t, id, "kv/list", `{"limit":`+limit+`}`, 422)
		if v.Error.Code != "too_large" {
			t.Fatal(v.Error)
		}
	}
	s.wantData(t, id, "kv/list", `{"offset":1,"limit":1}`, `{"keys":["a"],"total":3}`)
}
