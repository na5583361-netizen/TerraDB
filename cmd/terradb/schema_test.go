package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func TestSchemaSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "測定.db")
	input := `tables
SET 測定 "literal" 123
DeFiNe 測定 名前:sTrInG　値:int 有効:BOOL
DEFINE t 名前:BOOL
DEFINE T 名前:INT
TABLES
describe 測定
vAlIdAtE　測定 "東京 駅"	+012 true
VALIDATE 測定 "" -9223372036854775808 false
VALIDATE 測定 "true" 9223372036854775807 true
VALIDATE t false
VALIDATE T 0
KEYS
COUNT
RANGE 測定 測定
`
	want := `(empty)
OK
OK
OK
OK
T
t
測定
名前:STRING
値:INT
有効:BOOL
OK
OK
OK
OK
OK
測定
1
測定 "literal" 123
`
	for _, mode := range []string{":memory:", path} {
		if got := sessionAt(t, mode, input); got != want {
			t.Fatalf("%s got:\n%swant:\n%s", mode, got, want)
		}
	}
	if got := session(t, "TABLES"); got != "(empty)\n" {
		t.Fatalf("schemas leaked into another memory session: %q", got)
	}
	const check = "TABLES\nDESCRIBE 測定\nVALIDATE 測定 \"東京 駅\" -1 false\nGET 測定\n"
	const result = "T\nt\n測定\n名前:STRING\n値:INT\n有効:BOOL\nOK\n\"literal\" 123\n"
	if got := sessionAt(t, path, check+"COMPACT\n"+check); got != result+"OK\n"+result {
		t.Fatalf("before or after COMPACT: %q", got)
	}
	if got := sessionAt(t, path, check); got != result {
		t.Fatalf("reopening after COMPACT: %q", got)
	}
}

func TestParseValues(t *testing.T) {
	input := `"  前 後  " "" "引用\"\n\t\u732b\x00" -9223372036854775808 +9223372036854775807 010 false true  `
	want := []any{"  前 後  ", "", "引用\"\n\t猫\x00", int64(math.MinInt64), int64(math.MaxInt64), int64(10), false, true}
	if got, err := parseValues(input); err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseValues = %#v, %v, want %#v", got, err, want)
	}
}

func TestSchemaErrorsPreserveSession(t *testing.T) {
	for _, line := range []string{
		"DEFINE", "DEFINE u", "DEFINE u name", "DEFINE u :INT", "DEFINE u n:", "DEFINE u n:INT:",
		"DEFINE u 1n:BOOL", "DEFINE 1u n:BOOL", "DEFINE u n:ıNT", "DEFINE u n:ſTRING",
		"DEFINE u n:FLOAT", "DEFINE u n:INT n:BOOL", "DEFINE t new:INT",
		"TABLES extra", "DESCRIBE", "DESCRIBE t extra", "DESCRIBE unknown",
		"VALIDATE", "VALIDATE t", "VALIDATE unknown 1",
		`VALIDATE t "" 1`, `VALIDATE t "" 1 true 0`, `VALIDATE t 42 1 true`,
		`VALIDATE t "x" "1" true`, `VALIDATE t "x" 1 1`, `VALIDATE t "x" 1 "true"`,
		`VALIDATE t "" 9223372036854775808 true`, `VALIDATE t "" -9223372036854775809 false`,
		`VALIDATE t "" 1.0 true`, `VALIDATE t "" 0xA true`, `VALIDATE t "" 1_2 true`,
		`VALIDATE t "" 1 TRUE`, `VALIDATE t "" 1 f`, `VALIDATE t "" 1 null`,
		`VALIDATE t bare 1 false`, `VALIDATE t 'x' 1 false`, "VALIDATE t `x` 1 false",
		`VALIDATE t "open 1 false`, `VALIDATE t "x"1 true`, `VALIDATE t "x""y" true`,
		`VALIDATE t "\q" 1 false`, `VALIDATE t "\xff" 1 false`, "VALIDATE t \"\xff\" 1 false",
	} {
		input := "SET t value\nDEFINE t s:STRING i:INT b:BOOL\n" + line + "\n" +
			"TABLES\nDESCRIBE t\nVALIDATE t \"ok\" 0 false\nGET t\nCOUNT\n"
		got := session(t, input)
		msg, ok := strings.CutPrefix(got, "OK\nOK\nERR ")
		_, after, _ := strings.Cut(msg, "\n")
		if !ok || after != "t\ns:STRING\ni:INT\nb:BOOL\nOK\nvalue\n1\n" {
			t.Errorf("%q: expected one error and unchanged state, got %q", line, got)
		}
	}
}

func TestSchemaDiagnostics(t *testing.T) {
	input := `DEFINE 測定 値:INT
VALIDATE 測定 "1"
VALIDATE 測定 9223372036854775808
VALIDATE 測定 1 2
DESCRIBE 未登録
`
	want := `OK
ERR schema: column "値" expects INT
ERR value 1: integer outside int64 range
ERR schema: wrong value count for table "測定": expected 1, got 2
ERR schema: table "未登録" not found
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
}

func TestSchemaCommandLimits(t *testing.T) {
	var columns strings.Builder
	for i := range schema.MaxColumns {
		fmt.Fprintf(&columns, " x%d:INT", i)
	}
	values := strings.Repeat(" 1", schema.MaxColumns)
	input := "DEFINE t" + columns.String() + " extra:INT\nDEFINE t" + columns.String() +
		"\nVALIDATE t" + values + " 2\nVALIDATE t" + values
	want := fmt.Sprintf("ERR at most %d columns allowed\nOK\nERR at most %d values allowed\nOK\n", schema.MaxColumns, schema.MaxColumns)
	if got := session(t, input); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSchemaIOErrors(t *testing.T) {
	var db storage.DB
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if _, err := execute(executor.NewSession(&db), "DEFINE t n:INT", &out); !errors.Is(err, os.ErrClosed) || out.Len() != 0 {
		t.Fatalf("unexpected command reply %q or error %v for closed DB", out.String(), err)
	}

	path := filepath.Join(t.TempDir(), "output.db")
	err := start(path, strings.NewReader("DEFINE t n:INT\nDEFINE later n:INT\n"), &failingWriter{writesLeft: 1})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected reply failure, got %v", err)
	}
	if got := sessionAt(t, path, "TABLES\nDESCRIBE t"); got != "t\nn:INT\n" {
		t.Fatalf("unexpected state after reply failure: %q", got)
	}
}
