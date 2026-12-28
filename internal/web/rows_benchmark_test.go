package web

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// Compare three read paths on the same shuffled table. Check the JSON shape,
// row order and SQL plans outside the timed session.execute calls.
func BenchmarkWebRows(b *testing.B) {
	var db storage.DB
	s := session{exec: executor.NewSession(&db)}
	defer s.exec.Close()
	if _, err := s.query("CREATE TABLE items (id INT PRIMARY KEY)", false, false); err != nil {
		b.Fatal(err)
	}
	ids := rand.New(rand.NewPCG(12, 2)).Perm(10_000)
	rows := make([][]any, len(ids))
	for i, id := range ids {
		rows[i] = []any{int64(id)}
	}
	if err := db.ReplaceRows("items", rows); err != nil {
		b.Fatal(err)
	}

	ordered := make([]int, 25)
	for i := range ordered {
		ordered[i] = i
	}
	for _, tc := range []struct {
		name, op, request string
		wantIDs           []int
		total             int
		plan              string
		steps             int
	}{
		{"Table", "table", `{"name":"items","offset":0,"limit":25}`, ids[:25], len(ids), "", 0},
		{"SortLimit", "sql", `{"sql":"SELECT id FROM items ORDER BY id LIMIT 25"}`, ordered, 25,
			`[["TableScan(items)"],["Sort"],["Limit(25)"],["Project(id)"]]`, 4},
		{"PrimaryKey", "sql", `{"sql":"SELECT id FROM items WHERE id=5000"}`, []int{5000}, 1,
			`[["PrimaryKeyLookup(items.id)"],["Filter"],["Project(id)"]]`, 3},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(tc.request), &fields); err != nil {
				b.Fatal(err)
			}
			if tc.plan != "" {
				fields["explain"] = json.RawMessage("true")
				checkWebRows(b, &s, tc.op, fields, tc.plan, tc.steps)
				delete(fields, "explain")
			}
			want := make([][1]map[string]string, len(tc.wantIDs))
			for i, id := range tc.wantIDs {
				want[i][0] = map[string]string{"int": strconv.Itoa(id)}
			}
			encoded, err := json.Marshal(want)
			if err != nil {
				b.Fatal(err)
			}
			checkWebRows(b, &s, tc.op, fields, string(encoded), tc.total)
			for b.Loop() {
				if _, err := s.execute(tc.op, fields); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func checkWebRows(b *testing.B, s *session, op string, fields map[string]json.RawMessage, rows string, total int) {
	b.Helper()
	data, err := s.execute(op, fields)
	if err != nil {
		b.Fatal(err)
	}
	result := data.(map[string]any)
	got, err := json.Marshal(result["rows"])
	if err != nil || string(got) != rows || result["total"] != total {
		b.Fatalf("rows=%s total=%v err=%v, want %s total=%d", got, result["total"], err, rows, total)
	}
}
