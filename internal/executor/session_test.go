package executor

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func TestStatementErrorsPreserveTransaction(t *testing.T) {
	var db storage.DB
	run(t, &db, users)
	run(t, &db, "CREATE TABLE log (n INT NOT NULL)")
	run(t, &db, "INSERT INTO users VALUES (1,'a',20)")
	run(t, &db, "INSERT INTO users VALUES (2,'b',22)")
	if _, err := Execute(&db, parse(t, "BEGIN")); !errors.Is(err, storage.ErrTransaction) {
		t.Fatalf("stateless BEGIN: %v", err)
	}
	s := NewSession(&db)
	defer s.Close()
	must := func(input string) Result {
		t.Helper()
		r, err := s.Execute(parse(t, input))
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		return r
	}
	must("BEGIN")
	must("INSERT INTO log VALUES (1)")
	if got := must("UPDATE users SET age=21 WHERE age>=20"); got.RowsAffected != 2 {
		t.Fatalf("multi-row update: %v", got)
	}
	must("UPDATE users SET id=3 WHERE id=1")
	for _, tc := range []struct {
		input string
		want  error
	}{
		{"BEGIN", storage.ErrTransaction},
		{"UPDATE users SET id=4 WHERE age=21", schema.ErrInvalid},
		{"INSERT INTO users VALUES (3,'duplicate',1)", schema.ErrInvalid},
		{"INSERT INTO users VALUES (1,NULL,1)", schema.ErrInvalid},
		{"UPDATE users SET age='wrong' WHERE id=3", schema.ErrInvalid},
		{"DELETE FROM users", ErrInvalid},
		{"SELECT missing FROM log", ErrInvalid},
	} {
		got, err := s.Execute(parse(t, tc.input))
		if !errors.Is(err, tc.want) || !reflect.DeepEqual(got, Result{}) {
			t.Fatalf("%s: %v, %v", tc.input, got, err)
		}
	}
	must("EXPLAIN DELETE FROM users WHERE id=3")
	if got := must("SELECT name FROM users WHERE id=3"); !reflect.DeepEqual(got.Rows, [][]any{{"a"}}) {
		t.Fatalf("lost staged primary key: %v", got)
	}
	if got := must("SELECT * FROM users WHERE id=1"); len(got.Rows) != 0 {
		t.Fatalf("old key still visible: %v", got)
	}
	checkRows(t, &db, "SELECT * FROM log", []string{"n"})
	checkRows(t, &db, "SELECT age FROM users WHERE id=1", []string{"age"}, []any{int64(20)})
	must("INSERT INTO users VALUES (1,'c',NULL)")
	must("COMMIT")
	checkRows(t, &db, "SELECT * FROM log", []string{"n"}, []any{int64(1)})
	checkRows(t, &db, "SELECT id,age FROM users ORDER BY id", []string{"id", "age"},
		[]any{int64(1), nil}, []any{int64(2), int64(21)}, []any{int64(3), int64(21)})
	s.Close()
	if _, err := s.Execute(parse(t, "BEGIN")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed session: %v", err)
	}
}

func TestSessionView(t *testing.T) {
	var db storage.DB
	run(t, &db, "CREATE TABLE log (n INT NOT NULL)")
	owner, reader := NewSession(&db), NewSession(&db)
	defer owner.Close()
	defer reader.Close()
	for _, input := range []string{"BEGIN", "INSERT INTO log VALUES (1)"} {
		if _, err := owner.Execute(parse(t, input)); err != nil {
			t.Fatal(err)
		}
	}
	for session, want := range map[*Session]int{reader: 0, owner: 1} {
		view, err := session.View()
		if err != nil {
			t.Fatal(err)
		}
		if rows, err := view.Rows("log"); err != nil || len(rows) != want {
			t.Fatalf("want %d visible rows; got %v, %v", want, rows, err)
		}
	}
	owner.Close()
	if _, err := owner.View(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed session returned %v", err)
	}
}
