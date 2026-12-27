package schema

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestCatalogOwnsDefinitions(t *testing.T) {
	var c Catalog
	if len(c.Names()) != 0 {
		t.Fatal("nonempty initial catalog")
	}
	columns := []Column{{Name: "名前", Type: String}, {Name: "ID", Type: Int}, {Name: "id", Type: Bool}}
	want := slices.Clone(columns)
	for _, name := range []string{"利用者", "users", "Users", "が", "か\u3099"} {
		if err := c.Register(Table{name, columns}); err != nil {
			t.Fatal(err)
		}
	}
	columns[0].Type = Int
	names := c.Names()
	if !slices.Equal(names, []string{"Users", "users", "か\u3099", "が", "利用者"}) {
		t.Fatalf("unexpected table order: %q", names)
	}
	names[0] = "changed"
	got, err := c.Lookup("利用者")
	if err != nil {
		t.Fatal(err)
	}
	got.Columns[1].Name = "changed"
	next := c.Clone()
	if err := next.Register(Table{"new", columns}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Lookup("1invalid"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid table name: %v", err)
	}
	if _, err := c.Lookup("new"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("staged table in original catalog: %v", err)
	}
	for _, name := range c.Names() {
		got, err := c.Lookup(name)
		if err != nil || got.Name != name || !slices.Equal(got.Columns, want) {
			t.Fatalf("Lookup(%q) = %+v, %v", name, got, err)
		}
	}
}

func TestInvalidDefinitionIsNotRegistered(t *testing.T) {
	var c Catalog
	original := Table{"T", []Column{{Name: "x", Type: Int}}}
	if err := c.Register(original); err != nil {
		t.Fatal(err)
	}
	bad := []Table{
		{"T", []Column{{Name: "y", Type: String}}},
		{"empty", nil},
		{"dup", []Column{{Name: "x", Type: Int}, {Name: "x", Type: Bool}}},
		{"unknown", []Column{{Name: "x", Type: "FLOAT"}}},
		{"missing", []Column{{Name: "x", Type: ""}}},
	}
	for _, name := range []string{"", " ", "x y", "x:y", "1x", "！", "\u3099", "x\n", "\xff", strings.Repeat("名", 85) + "a"} {
		bad = append(bad, Table{name, original.Columns}, Table{"Bad", []Column{{Name: name, Type: Int}}})
	}
	for _, table := range bad {
		if err := c.Register(table); !errors.Is(err, ErrInvalid) {
			t.Errorf("Register(%+v) = %v, want ErrInvalid", table, err)
		}
	}
	got, err := c.Lookup("T")
	if err != nil || !slices.Equal(got.Columns, original.Columns) || !slices.Equal(c.Names(), []string{"T"}) {
		t.Fatalf("rejected registration changed catalog: %+v, %v", c, err)
	}
}

func TestCatalogLimits(t *testing.T) {
	var c Catalog
	cols := make([]Column, MaxColumns+1)
	for i := range cols {
		cols[i] = Column{Name: fmt.Sprintf("_%d", i), Type: Int}
	}
	name := strings.Repeat("名", MaxNameBytes/3)
	cols[0].Name = name
	if err := c.Register(Table{name, cols}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too many columns: %v", err)
	}
	if err := c.Register(Table{name, cols[:MaxColumns]}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < MaxTables; i++ {
		if err := c.Register(Table{fmt.Sprintf("t%d", i), cols[:1]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Register(Table{"extra", cols[:1]}); !errors.Is(err, ErrInvalid) || c.Len() != MaxTables {
		t.Fatalf("too many tables: %v", err)
	}
}

func TestValidateRow(t *testing.T) {
	var c Catalog
	for _, table := range []Table{
		{"測定", []Column{{Name: "場所", Type: String}, {Name: "値", Type: Int}, {Name: "有効", Type: Bool}}},
		{"記録", []Column{{Name: "場所", Type: Int}, {Name: "値", Type: String}, {Name: "有効", Type: Bool}}},
	} {
		if err := c.Register(table); err != nil {
			t.Fatal(err)
		}
	}
	for _, values := range [][]any{
		nil, {""}, {"", int64(1), true, nil},
		{nil, int64(1), true}, {"\xff", int64(1), true}, {int64(1), "x", true},
		{"", "1", false}, {"", 1, false}, {"", 1.0, true}, {"", uint64(1), true},
		{"", int64(0), "false"}, {"", int64(0), 1}, {"", int64(0), nil},
	} {
		if err := c.ValidateRow("測定", values); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted invalid row %#v: %v", values, err)
		}
	}
	if err := c.ValidateRow("未登録", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown table: %v", err)
	}
	for _, values := range [][]any{
		{"", int64(math.MinInt64), false},
		{"東京 駅\x00\n", int64(math.MaxInt64), true},
	} {
		if err := c.ValidateRow("測定", values); err != nil {
			t.Fatal(err)
		}
		if err := c.ValidateRow("記録", values); !errors.Is(err, ErrInvalid) {
			t.Fatalf("wrong column order: %v", err)
		}
		values[0], values[1] = values[1], values[0]
		if err := c.ValidateRow("記録", values); err != nil {
			t.Fatal(err)
		}
	}
}

func TestColumnConstraintsAndDrop(t *testing.T) {
	var c Catalog
	id := Column{Name: "id", Type: Int, PrimaryKey: true}
	second := Column{Name: "x", Type: String, PrimaryKey: true}
	if err := c.Register(Table{"t", []Column{id, second}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("multiple keys: %v", err)
	}
	second.Nullable = true
	if err := c.Register(Table{"t", []Column{second}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nullable key: %v", err)
	}
	second.PrimaryKey = false
	if err := c.Register(Table{"t", []Column{id, second}}); err != nil {
		t.Fatal(err)
	}
	if err := c.ValidateRow("t", []any{int64(1), nil}); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{{nil, ""}, {int64(1), true}} {
		if !errors.Is(c.ValidateRow("t", row), ErrInvalid) {
			t.Fatalf("accepted %#v", row)
		}
	}
	staged := c.Clone()
	if err := staged.Drop("t"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(staged.Drop("t"), ErrInvalid) || staged.Len() != 0 || c.Len() != 1 {
		t.Fatal("invalid staged drop")
	}
}
