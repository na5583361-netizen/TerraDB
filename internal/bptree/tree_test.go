package bptree

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// Walk child pointers independently of the leaf links and lookup code. Return
// the common leaf depth so callers can also check root growth and contraction.
func checkTree(t *testing.T, tree *Tree[int64], want map[string]int64) int {
	t.Helper()
	if tree.Count() != len(want) || (tree.root == nil) != (len(want) == 0) {
		t.Fatalf("count %d, root nil %t, want %d keys", tree.Count(), tree.root == nil, len(want))
	}
	if tree.root == nil {
		return -1
	}
	seen := make(map[*node[int64]]bool)
	var prev *node[int64]
	depth, count := -1, 0
	var visit func(*node[int64], int) string
	visit = func(n *node[int64], level int) string {
		if n == nil || seen[n] {
			t.Fatalf("nil or repeated child at level %d", level)
		}
		seen[n] = true
		minKeys := (order+1)/2 - 1
		if n.leaf() {
			minKeys = order / 2
		}
		if level == 0 {
			minKeys = 1
		}
		if len(n.keys) < minKeys || len(n.keys) >= order {
			t.Fatalf("level %d has %d keys, want %d..%d", level, len(n.keys), minKeys, order-1)
		}
		for i := 1; i < len(n.keys); i++ {
			if n.keys[i-1] >= n.keys[i] {
				t.Fatalf("keys out of order: %q", n.keys)
			}
		}
		if !n.leaf() {
			if len(n.children) != len(n.keys)+1 || len(n.values) != 0 || n.next != nil {
				t.Fatalf("invalid internal node at level %d", level)
			}
			first := visit(n.children[0], level+1)
			for i, sep := range n.keys {
				if got := visit(n.children[i+1], level+1); got != sep {
					t.Fatalf("separator %q, right subtree starts at %q", sep, got)
				}
			}
			return first
		}
		if depth == -1 {
			depth = level
		}
		if depth != level || len(n.values) != len(n.keys) {
			t.Fatalf("leaf depth %d (want %d), %d keys, %d values", level, depth, len(n.keys), len(n.values))
		}
		if prev != nil && (prev.next != n || prev.keys[len(prev.keys)-1] >= n.keys[0]) {
			t.Fatalf("broken link or overlapping leaves before %q", n.keys[0])
		}
		prev = n
		count += len(n.keys)
		for i, key := range n.keys {
			if value, ok := want[key]; !ok || n.values[i] != value {
				t.Fatalf("unexpected leaf entry %q = %d", key, n.values[i])
			}
		}
		return n.keys[0]
	}
	visit(tree.root, 0)
	if prev.next != nil || count != len(want) {
		t.Fatalf("last link nil %t, reached %d of %d keys", prev.next == nil, count, len(want))
	}
	return depth
}

func checkRange(t *testing.T, tree *Tree[int64], want map[string]int64, start, end string) {
	t.Helper()
	var expected []string
	for key := range want {
		if start <= key && key <= end {
			expected = append(expected, key)
		}
	}
	slices.Sort(expected)
	var got []string
	for key, value := range tree.Range(start, end) {
		got = append(got, key)
		if len(got) > len(expected) || value != want[key] {
			t.Fatalf("unexpected entry %q = %d in [%q, %q]", key, value, start, end)
		}
	}
	if !slices.Equal(got, expected) {
		t.Fatalf("Range(%q, %q) = %q, want %q", start, end, got, expected)
	}
}

func TestInsertAndMassDelete(t *testing.T) {
	const size = 20000
	keys := make([]string, size)
	for i := range keys {
		keys[i] = fmt.Sprintf("sensor:%05d", i)
	}
	for _, mode := range []string{"ascending", "descending", "random"} {
		t.Run(mode, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(4, 20))
			input := slices.Clone(keys)
			switch mode {
			case "descending":
				slices.Reverse(input)
			case "random":
				rng.Shuffle(size, func(i, j int) { input[i], input[j] = input[j], input[i] })
			}
			var tree Tree[int64]
			want := make(map[string]int64)
			for i, key := range input {
				tree.Set(key, int64(i))
				want[key] = int64(i)
				if i < order*2 || i%1024 == 0 {
					checkTree(t, &tree, want)
				}
			}
			if depth := checkTree(t, &tree, want); depth < 2 {
				t.Fatalf("expected internal splits, depth %d", depth)
			}
			if !slices.Equal(tree.Keys(), keys) {
				t.Fatal("full scan differs from sorted keys")
			}
			for key, value := range want {
				if got, ok := tree.Get(key); !ok || got != value {
					t.Fatalf("Get(%q) = %d, %t, want %d", key, got, ok, value)
				}
			}
			checkRange(t, &tree, want, "sensor:00017", "sensor:19388")
			for i, key := range input {
				if !tree.Delete(key) || tree.Exists(key) {
					t.Fatalf("failed to delete %q", key)
				}
				delete(want, key)
				if i%1024 == 0 || len(want) < order*2 {
					checkTree(t, &tree, want)
				}
			}
			tree.Set("again", 0)
			checkTree(t, &tree, map[string]int64{"again": 0})
		})
	}
}

func TestRootSplitRedistributeAndShrink(t *testing.T) {
	for _, side := range []string{"left", "right"} {
		t.Run(side, func(t *testing.T) {
			var tree Tree[int64]
			want := make(map[string]int64)
			set := func(key string, value int64) {
				tree.Set(key, value)
				want[key] = value
			}
			for i := range order - 1 {
				set(fmt.Sprintf("k%03d", i), int64(i))
			}
			set("k000", -1) // A full leaf must not split on overwrite.
			if checkTree(t, &tree, want) != 0 {
				t.Fatal("split on overwrite")
			}
			set("z", 42)
			if checkTree(t, &tree, want) != 1 {
				t.Fatal("expected new root")
			}
			// Give just one sibling a spare entry and underfill the other.
			extra, victim := "a", "z"
			if side == "right" {
				extra, victim = "zz", "k000"
			}
			set(extra, 99)
			tree.Delete(victim)
			delete(want, victim)
			if checkTree(t, &tree, want) != 1 || len(tree.root.children) != 2 {
				t.Fatal("expected redistribution")
			}
			tree.Delete(extra)
			delete(want, extra)
			if checkTree(t, &tree, want) != 0 {
				t.Fatal("expected merged leaf as root")
			}
		})
	}
}

func TestRangeBoundsAndEarlyStop(t *testing.T) {
	var tree Tree[int64]
	want := make(map[string]int64)
	checkRange(t, &tree, want, "", "z")
	if tree.Keys() != nil || tree.Delete("missing") || tree.Exists("missing") {
		t.Fatal("empty tree contains a key")
	}
	for i, key := range []string{"猫", "A", "a", "aa", "", "あ", "10", "2", "a\x00", "\xff", "\xffa"} {
		want[key] = int64(i)
		tree.Set(key, int64(i))
	}
	for _, bounds := range [][2]string{
		{"", ""}, {"", "\xffa"}, {"a", "a"}, {"A", "あ"}, {"a", "A"},
		{"ab", "b"}, {"1", "3"}, {"あ", "猫"}, {"\xffb", "\xffc"},
	} {
		checkRange(t, &tree, want, bounds[0], bounds[1])
	}
	if !slices.Equal(tree.Keys(), slices.Sorted(maps.Keys(want))) {
		t.Fatal("All omitted a key")
	}
	for key := range tree.Range("a", "猫") {
		if key != "a" {
			t.Fatal("incorrect lower bound")
		}
		break
	}
}

func TestRandomOperations(t *testing.T) {
	var tree Tree[int64]
	want := make(map[string]int64)
	rng := rand.New(rand.NewPCG(4, 2026))
	key := func() string { return fmt.Sprintf("k%04d", rng.IntN(1200)) }
	for step := range 12000 {
		k := key()
		switch rng.IntN(6) {
		case 0, 1:
			value := rng.Int64()
			tree.Set(k, value)
			want[k] = value
		case 2, 3:
			_, present := want[k]
			if tree.Delete(k) != present {
				t.Fatalf("step %d: Delete(%q), expected %t", step, k, present)
			}
			delete(want, k)
		case 4:
			other := key()
			checkRange(t, &tree, want, min(k, other), max(k, other))
		case 5:
			if !slices.Equal(tree.Keys(), slices.Sorted(maps.Keys(want))) {
				t.Fatalf("step %d: scan differs from sorted map", step)
			}
		}
		value, present := want[k]
		if got, ok := tree.Get(k); got != value || ok != present {
			t.Fatalf("step %d: Get(%q) = %d, %t, want %d, %t", step, k, got, ok, value, present)
		}
		checkTree(t, &tree, want)
	}
}

func TestKeyPage(t *testing.T) {
	var tree Tree[int]
	if page := tree.KeyPage(0, 25); page == nil || len(page) != 0 {
		t.Fatalf("empty tree: %#v", page)
	}
	for _, i := range rand.New(rand.NewPCG(12, 3)).Perm(1500) {
		tree.Set(sensor(i), i)
	}
	for i := 0; i < 1500; i += 3 {
		tree.Delete(sensor(i))
	}
	want := tree.Keys()
	for offset := 0; offset <= len(want); offset++ {
		for _, limit := range []int{0, 1, 25, 100} {
			got := tree.KeyPage(offset, limit)
			if got == nil || !slices.Equal(got, want[offset:min(offset+limit, len(want))]) {
				t.Fatalf("offset %d limit %d: %q", offset, limit, got)
			}
		}
	}
	page := tree.KeyPage(0, 2)
	page[0] = "edited"
	tree.Delete(want[0])
	if page[1] != want[1] || !slices.Equal(tree.Keys(), want[1:]) {
		t.Fatal("tree and page share mutable storage")
	}
}
