package executor

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

type sessionCall struct {
	exec  func(sql.Statement) (Result, error)
	input string
}

type sessionReply struct {
	result Result
	err    error
}

// Start one statement per session together. Return in argument order, so a
// test can allow either winner without relying on sleeps or scheduler order.
func together(t *testing.T, calls ...sessionCall) []sessionReply {
	t.Helper()
	stmts := make([]sql.Statement, len(calls))
	for i, call := range calls {
		stmts[i] = parse(t, call.input)
	}
	start := make(chan struct{})
	done := make(chan struct{}, len(calls))
	replies := make([]sessionReply, len(calls))
	for i, call := range calls {
		go func() {
			<-start
			replies[i].result, replies[i].err = call.exec(stmts[i])
			done <- struct{}{}
		}()
	}
	close(start)
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for range calls {
		select {
		case <-done:
		case <-timeout.C:
			t.Fatalf("concurrent statements blocked during %s", calls[0].input)
		}
	}
	return replies
}

func TestConcurrentSessions(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		checkConcurrentSessions(t, new(storage.DB))
	})
	t.Run("file", func(t *testing.T) {
		db, err := storage.Open(filepath.Join(t.TempDir(), "sessions.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		checkConcurrentSessions(t, db)
	})
}

func checkConcurrentSessions(t *testing.T, db *storage.DB) {
	run(t, db, users)
	run(t, db, "INSERT INTO users VALUES(1,'a',20)")
	run(t, db, "INSERT INTO users VALUES(2,'b',20)")
	autocommit := func(stmt sql.Statement) (Result, error) { return Execute(db, stmt) }
	writer, reader := NewSession(db), NewSession(db)

	begins := together(t, sessionCall{writer.Execute, "BEGIN"}, sessionCall{reader.Execute, "BEGIN"})
	if begins[0].err != nil {
		writer, reader = reader, writer
		begins[0], begins[1] = begins[1], begins[0]
	}
	if begins[0].err != nil || !errors.Is(begins[1].err, storage.ErrTransaction) {
		t.Fatalf("expected one BEGIN winner, got %v and %v", begins[0].err, begins[1].err)
	}
	// A failed contender has no authority over the winning transaction.
	for _, input := range []string{"COMMIT", "ROLLBACK"} {
		if _, err := reader.Execute(parse(t, input)); !errors.Is(err, storage.ErrTransaction) {
			t.Fatalf("%s from a different session: %v", input, err)
		}
	}
	for _, input := range []string{
		"INSERT INTO users VALUES(3,'c',30)", "UPDATE users SET age=1 WHERE id=1",
		"DELETE FROM users WHERE id=1", "CREATE TABLE other (x INT)", "DROP TABLE users",
	} {
		for _, reply := range together(t, sessionCall{reader.Execute, input}, sessionCall{autocommit, input}) {
			if !errors.Is(reply.err, storage.ErrTransaction) {
				t.Fatalf("%s during another session's transaction: %v", input, reply.err)
			}
		}
	}

	must := func(s *Session, input string) Result {
		t.Helper()
		result, err := s.Execute(parse(t, input))
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		return result
	}
	const scan = "SELECT age FROM users ORDER BY id"
	const lookup = "SELECT age FROM users WHERE id=1"
	before := [][]any{{int64(20)}, {int64(20)}}
	after := [][]any{{int64(21)}, {int64(21)}}
	must(writer, "UPDATE users SET age=21 WHERE id=1")
	if got := must(writer, lookup); !reflect.DeepEqual(got.Rows, after[:1]) {
		t.Fatalf("writer lookup missed staged row: %v", got)
	}
	if got := must(reader, lookup); !reflect.DeepEqual(got.Rows, before[:1]) {
		t.Fatalf("reader lookup saw staged row: %v", got)
	}

	// A SELECT racing the second update must see neither change. A SELECT
	// racing COMMIT can see both old rows or both new rows, never one of each.
	for _, input := range []string{"UPDATE users SET age=21 WHERE id=2", "COMMIT"} {
		replies := together(t, sessionCall{writer.Execute, input}, sessionCall{reader.Execute, scan}, sessionCall{autocommit, scan})
		for _, reply := range replies {
			if reply.err != nil {
				t.Fatalf("during %s: %v", input, reply.err)
			}
		}
		for _, reply := range replies[1:] {
			rows := reply.result.Rows
			if !reflect.DeepEqual(rows, before) && !(input == "COMMIT" && reflect.DeepEqual(rows, after)) {
				t.Fatalf("unexpected snapshot during %s: %v", input, rows)
			}
		}
	}
	if got := must(reader, scan); !reflect.DeepEqual(got.Rows, after) {
		t.Fatalf("reader after commit: %v", got)
	}

	// Each way of ending a transaction must release the writer reservation.
	must(reader, "BEGIN")
	must(reader, "DELETE FROM users WHERE id=1")
	must(reader, "ROLLBACK")
	must(writer, "BEGIN")
	must(writer, "DELETE FROM users WHERE id=2")
	writer.Close()
	must(reader, "BEGIN")
	if got := must(reader, scan); !reflect.DeepEqual(got.Rows, after) {
		t.Fatalf("discarded changes leaked: %v", got)
	}
	reader.Close()

	// Autocommits may serialize or conflict, but neither can silently undo
	// the other's acknowledged change by publishing a stale table copy.
	updates := together(t,
		sessionCall{autocommit, "UPDATE users SET age=22 WHERE id=1"},
		sessionCall{autocommit, "UPDATE users SET age=23 WHERE id=2"},
	)
	want := [][]any{{int64(21)}, {int64(21)}}
	for i, reply := range updates {
		if reply.err == nil && reply.result.RowsAffected == 1 {
			want[i][0] = int64(22 + i)
		} else if !errors.Is(reply.err, storage.ErrTransaction) {
			t.Fatalf("autocommit %d: %+v", i, reply)
		}
	}
	if reflect.DeepEqual(want, after) {
		t.Fatal("both autocommits rejected without a writer")
	}
	checkRows(t, db, scan, []string{"age"}, want...)
}
