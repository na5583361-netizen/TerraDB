package web

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

const maxRows = 100

func (s *session) transaction() (active, dirty bool) {
	return s.exec.InTransaction(), s.dirty
}

// Only known input and conflict errors can be relayed to the browser. Other
// storage errors may contain paths or signal an uncertain commit.
func (s *session) execute(op string, fields map[string]json.RawMessage) (any, error) {
	data, err := s.dispatch(op, fields)
	switch {
	case errors.Is(err, storage.ErrTransaction):
		return nil, &apiError{Status: 409, Code: "conflict", Message: "取引状態または書き込みの競合を確認してください。 " + err.Error()}
	case errors.Is(err, executor.ErrInvalid), errors.Is(err, schema.ErrInvalid):
		return nil, &apiError{Status: 422, Code: "sql", Message: err.Error()}
	case errors.Is(err, storage.ErrInMemory):
		return nil, &apiError{Status: 409, Code: "conflict", Message: "メモリモードでは COMPACT を実行できません。"}
	}
	return data, err
}

func invalidInput(message string) error {
	return &apiError{Status: 400, Code: "invalid", Message: message}
}

func confirmation(kind string) error {
	return &apiError{Status: 409, Code: "confirm", Message: kind + " を実行しますか？"}
}

func resultTooLarge() error {
	return &apiError{Status: 422, Code: "too_large", Message: "結果が 4 MiB を超えています。取得範囲を絞ってください。"}
}

func (s *session) dispatch(op string, fields map[string]json.RawMessage) (any, error) {
	db := s.exec.DB()
	switch op {
	case "status":
		if err := decode(fields, &struct{}{}); err != nil {
			return nil, err
		}
		return s.status()
	case "table":
		var req struct {
			Name       string `json:"name"`
			SchemaOnly bool   `json:"schemaOnly"`
			Offset     int    `json:"offset"`
			Limit      *int   `json:"limit"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if !schema.ValidName(req.Name) {
			return nil, invalidInput("テーブル名を確認してください。")
		}
		limit, err := pageSize(req.Offset, req.Limit)
		if err != nil {
			return nil, err
		}
		if req.SchemaOnly {
			limit = 0
		}
		return s.table(req.Name, req.Offset, limit)
	case "sql":
		var req struct {
			SQL     string `json:"sql"`
			Explain bool   `json:"explain"`
			Confirm bool   `json:"confirm"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.SQL) == "" {
			return nil, invalidInput("SQL を入力してください。")
		}
		return s.query(req.SQL, req.Explain, req.Confirm)
	case "kv/list":
		var req struct {
			Search string `json:"search"`
			Start  string `json:"start"`
			End    string `json:"end"`
			Offset int    `json:"offset"`
			Limit  *int   `json:"limit"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if req.End != "" && req.Start > req.End {
			return nil, invalidInput("範囲の開始キーが終了キーを超えています。")
		}
		limit, err := pageSize(req.Offset, req.Limit)
		if err != nil {
			return nil, err
		}
		return listKeys(db.Keys(), req.Search, req.Start, req.End, req.Offset, limit)
	case "kv/get":
		var req struct {
			Key string `json:"key"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if req.Key == "" {
			return nil, invalidInput("キーが必要です。")
		}
		value, found, err := db.Get(req.Key)
		if err != nil {
			return nil, err
		}
		if err := checkText(value); err != nil {
			return nil, err
		}
		return map[string]any{"value": value, "found": found}, nil
	case "kv/set":
		var req struct {
			Key    string  `json:"key"`
			Value  *string `json:"value"`
			Create bool    `json:"create"`
			Update bool    `json:"update"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if req.Key == "" || req.Value == nil || (req.Create && req.Update) {
			return nil, invalidInput("キーと値を指定し、登録か更新の一方を選んでください。")
		}
		var err error
		if req.Create || req.Update {
			var written bool
			written, err = db.SetIf(req.Key, *req.Value, req.Update)
			if !written && err == nil {
				return nil, &apiError{Status: 409, Code: "conflict", Message: "登録状況が指定と一致しません。キーを再取得してください。"}
			}
		} else {
			err = db.Set(req.Key, *req.Value)
		}
		if errors.Is(err, storage.ErrInvalidRecord) {
			return nil, invalidInput(err.Error())
		}
		return struct{}{}, err
	case "kv/delete":
		var req struct {
			Key     string `json:"key"`
			Confirm bool   `json:"confirm"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if req.Key == "" {
			return nil, invalidInput("キーが必要です。")
		}
		if !req.Confirm {
			return nil, confirmation("DELETE")
		}
		found, err := db.Delete(req.Key)
		return map[string]bool{"found": found}, err
	case "compact":
		var req struct {
			Confirm bool `json:"confirm"`
		}
		if err := decode(fields, &req); err != nil {
			return nil, err
		}
		if !req.Confirm {
			return nil, confirmation("COMPACT")
		}
		before, after, err := db.CompactSizes()
		return map[string]string{"before": decimal(before), "after": decimal(after)}, err
	default:
		return nil, &apiError{Status: 404, Code: "not_found", Message: "指定された操作はありません。"}
	}
}

func pageSize(offset int, limit *int) (int, error) {
	if offset < 0 || (limit != nil && (*limit < 1 || *limit > maxRows)) {
		return 0, invalidInput("offset は 0 以上、limit は 1 から 100 までです。")
	}
	if limit == nil {
		return 25, nil
	}
	return *limit, nil
}

func decimal(n int64) string { return strconv.FormatInt(n, 10) }

func (s *session) status() (any, error) {
	view, err := s.exec.View()
	if err != nil {
		return nil, err
	}
	stats, err := s.exec.DB().Stats()
	if err != nil {
		return nil, err
	}
	counts := view.TableCounts()
	tables := make([]map[string]any, 0, len(counts))
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		tables = append(tables, map[string]any{"name": name, "count": counts[name]})
	}
	return map[string]any{"tables": tables, "stats": map[string]any{
		"keys": stats.ActiveKeys, "records": decimal(stats.TotalRecords),
		"obsolete": decimal(stats.ObsoleteRecords), "size": decimal(stats.FileSize),
		"before": decimal(stats.BeforeBytes), "after": decimal(stats.AfterBytes),
	}}, nil
}

func (s *session) table(name string, offset, limit int) (any, error) {
	view, err := s.exec.View()
	if err != nil {
		return nil, err
	}
	table, err := view.DescribeTable(name)
	if err != nil {
		return nil, err
	}
	rows, total, err := view.RowPage(name, offset, limit)
	if err != nil {
		return nil, err
	}
	columns := make([]map[string]any, len(table.Columns))
	for i, c := range table.Columns {
		columns[i] = map[string]any{"name": c.Name, "type": c.Type, "primaryKey": c.PrimaryKey, "nullable": c.Nullable}
	}
	rows, err = displayRows(rows)
	return map[string]any{"columns": columns, "rows": rows, "total": total}, err
}

func (s *session) query(input string, explain, confirm bool) (any, error) {
	stmt, err := sql.Parse(input)
	if err != nil {
		if e, ok := errors.AsType[*sql.Error](err); ok {
			return nil, &apiError{Status: 422, Code: "sql", Line: e.Pos.Line, Column: e.Pos.Column, Message: e.Message}
		}
		return nil, err
	}
	// Wrap an already parsed statement. The executor only plans queries,
	// so EXPLAIN can never run a mutation or transaction control statement.
	if _, already := stmt.(sql.Explain); explain && !already {
		stmt = sql.Explain{Statement: stmt}
	}
	switch stmt.(type) {
	case sql.DropTable, sql.Delete, sql.Update:
		if !confirm {
			return nil, confirmation(stmt.Kind())
		}
	}
	result, err := s.exec.Execute(stmt)
	if !s.exec.InTransaction() {
		s.dirty = false
	} else if result.RowsAffected > 0 {
		s.dirty = true
	}
	if err != nil {
		return nil, err
	}
	if result.Columns == nil {
		result.Columns = []string{}
	}
	rows, err := displayRows(result.Rows)
	return map[string]any{
		"kind": stmt.Kind(), "columns": result.Columns, "rows": rows,
		"affected": result.RowsAffected, "total": len(result.Rows),
	}, err
}

// Both the executor and RowPage return caller-owned rows. Limit raw text
// before JSON escaping and preserve INT values separately from SQL strings.
func displayRows(rows [][]any) ([][]any, error) {
	if rows == nil {
		return [][]any{}, nil
	}
	rows = rows[:min(maxRows, len(rows))]
	remaining := maxResponse
	for _, row := range rows {
		for i, cell := range row {
			switch value := cell.(type) {
			case int64:
				row[i] = struct {
					Value int64 `json:"int,string"`
				}{value}
			case string:
				remaining -= len(value)
				if remaining < 0 {
					return nil, resultTooLarge()
				}
			}
		}
	}
	return rows, nil
}

// The v1 key store permits arbitrary bytes. Never accept JSON's lossy
// replacement of invalid UTF-8, particularly in a key used for later writes.
func checkText(value string) error {
	if len(value) > maxResponse {
		return resultTooLarge()
	}
	if !utf8.ValidString(value) {
		return &apiError{Status: 422, Code: "invalid", Message: "UTF-8 として表示できないデータです。"}
	}
	return nil
}

func listKeys(all []string, search, start, end string, offset, limit int) (any, error) {
	total := 0
	keys := make([]string, 0, limit)
	remaining := maxResponse
	for _, key := range all {
		if end != "" && key > end {
			break
		}
		if key < start || !strings.Contains(key, search) {
			continue
		}
		if total >= offset && len(keys) < limit {
			remaining -= len(key)
			if remaining < 0 {
				return nil, resultTooLarge()
			}
			if err := checkText(key); err != nil {
				return nil, err
			}
			keys = append(keys, key)
		}
		total++
	}
	return map[string]any{"keys": keys, "total": total}, nil
}
