package executor

import (
	"fmt"
	"os"

	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// Session processes one client's statements in order. Concurrent clients
// create distinct sessions over the same DB.
type Session struct {
	db *storage.DB
	tx *storage.Tx
}

func NewSession(db *storage.DB) *Session { return &Session{db: db} }

// DB provides the CLI's non-SQL commands with the same guarded database.
func (s *Session) DB() *storage.DB { return s.db }

// InTransaction reports whether a BEGIN remains open for this session.
func (s *Session) InTransaction() bool { return s.tx != nil }

// View returns one consistent snapshot of schemas and data for this client,
// including any pending writes by the owner of this session.
func (s *Session) View() (storage.View, error) {
	if s.db == nil {
		return storage.View{}, os.ErrClosed
	}
	if s.tx != nil {
		return s.tx.View()
	}
	return s.db.View()
}

// Close discards unfinished work but leaves the shared database open.
func (s *Session) Close() {
	if s.tx != nil {
		s.tx.Rollback()
		s.tx = nil
	}
	s.db = nil
}

// Execute processes a single autocommit statement. Transaction control needs
// a persistent Session so that only the owner can finish the transaction.
func Execute(db *storage.DB, stmt sql.Statement) (Result, error) {
	if _, ok := stmt.(sql.Begin); ok {
		return Result{}, fmt.Errorf("%w: BEGIN requires a session", storage.ErrTransaction)
	}
	return NewSession(db).Execute(stmt)
}

// Execute checks control statements before dispatching ordinary SQL. A
// rejected statement never ends an explicit transaction.
func (s *Session) Execute(stmt sql.Statement) (Result, error) {
	if s.db == nil {
		return Result{}, os.ErrClosed
	}
	switch command := stmt.(type) {
	case sql.Begin:
		if s.tx != nil {
			return Result{}, fmt.Errorf("%w: transaction already active", storage.ErrTransaction)
		}
		tx, err := s.db.Begin()
		s.tx = tx
		return Result{}, err
	case sql.Commit, sql.Rollback:
		tx := s.tx
		if tx == nil {
			return Result{}, fmt.Errorf("%w: no active transaction", storage.ErrTransaction)
		}
		s.tx = nil
		if _, ok := stmt.(sql.Commit); ok {
			return Result{}, tx.Commit()
		}
		return Result{}, tx.Rollback()
	case sql.CreateTable:
		return Result{}, createTable(s.db, command)
	case sql.DropTable:
		return Result{}, s.db.DropTable(command.Table)
	}

	if s.tx != nil {
		return executeTx(s.tx, stmt)
	}
	switch stmt.(type) {
	case sql.Insert, sql.Update, sql.Delete:
		// Reserve before reading: two writers must never build replacements
		// from the same pre-update rows and silently lose one update.
		tx, err := s.db.Begin()
		if err != nil {
			return Result{}, err
		}
		result, err := executeTx(tx, stmt)
		if err != nil {
			tx.Rollback()
			return Result{}, err
		}
		if err := tx.Commit(); err != nil {
			return Result{}, err
		}
		return result, nil
	default:
		view, err := s.db.View()
		if err != nil {
			return Result{}, err
		}
		return executeRows(view, nil, stmt)
	}
}

func executeTx(tx *storage.Tx, stmt sql.Statement) (Result, error) {
	view, err := tx.View()
	if err != nil {
		return Result{}, err
	}
	return executeRows(view, tx, stmt)
}
