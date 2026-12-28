// Package bptree implements an in-memory B+ tree ordered by Go string comparison.
package bptree

import (
	"iter"
	"slices"
	"sort"
)

// An internal node has at most order children. Leaves hold at most order-1 pairs.
const order = 32

// Tree is for sequential use. Its zero value is empty. Do not copy a populated
// tree or change it while iterating over it.
type Tree[V any] struct {
	root  *node[V]
	count int
}

type node[V any] struct {
	keys []string
	// Internal nodes only. keys[i] is the minimum key in children[i+1].
	children []*node[V]
	// Leaves only. values[i] belongs to keys[i].
	values []V
	next   *node[V]
}

func (n *node[V]) leaf() bool { return len(n.children) == 0 }

// Equality goes right because a separator is included in its right subtree.
func (n *node[V]) childIndex(key string) int {
	return sort.Search(len(n.keys), func(i int) bool { return n.keys[i] > key })
}

func (t *Tree[V]) findLeaf(key string) *node[V] {
	n := t.root
	for n != nil && !n.leaf() {
		n = n.children[n.childIndex(key)]
	}
	return n
}

// Count returns the number of distinct keys.
func (t *Tree[V]) Count() int { return t.count }

// Get returns the value and whether the key exists.
func (t *Tree[V]) Get(key string) (V, bool) {
	if n := t.findLeaf(key); n != nil {
		if i, ok := slices.BinarySearch(n.keys, key); ok {
			return n.values[i], true
		}
	}
	var zero V
	return zero, false
}

// Exists reports whether the key is present, even if its value is empty.
func (t *Tree[V]) Exists(key string) bool {
	_, ok := t.Get(key)
	return ok
}

// Set inserts a key or replaces its current value.
func (t *Tree[V]) Set(key string, value V) {
	if t.root == nil {
		t.root = &node[V]{}
	}
	if pivot, right := t.insert(t.root, key, value); right != nil {
		t.root = &node[V]{keys: []string{pivot}, children: []*node[V]{t.root, right}}
	}
}

// A split returns the separator and the new right sibling to the parent.
// The original node stays in place as the left sibling.
func (t *Tree[V]) insert(n *node[V], key string, value V) (string, *node[V]) {
	if n.leaf() {
		i, found := slices.BinarySearch(n.keys, key)
		if found {
			n.values[i] = value
			return "", nil
		}
		n.keys = slices.Insert(n.keys, i, key)
		n.values = slices.Insert(n.values, i, value)
		t.count++
	} else {
		i := n.childIndex(key)
		pivot, right := t.insert(n.children[i], key, value)
		if right == nil {
			return "", nil
		}
		n.keys = slices.Insert(n.keys, i, pivot)
		n.children = slices.Insert(n.children, i+1, right)
	}
	if len(n.keys) < order {
		return "", nil
	}
	return n.split()
}

func (n *node[V]) split() (string, *node[V]) {
	mid := len(n.keys) / 2
	pivot := n.keys[mid]
	right := &node[V]{}
	if n.leaf() {
		// Copy the pivot up. Its key and value stay in the leaf chain.
		right.keys = slices.Clone(n.keys[mid:])
		right.values = slices.Clone(n.values[mid:])
		n.values = slices.Delete(n.values, mid, len(n.values))
		right.next, n.next = n.next, right
	} else {
		// Move the pivot up. Its right child starts the new subtree.
		right.keys = slices.Clone(n.keys[mid+1:])
		right.children = slices.Clone(n.children[mid+1:])
		n.children = slices.Delete(n.children, mid+1, len(n.children))
	}
	n.keys = slices.Delete(n.keys, mid, len(n.keys))
	return pivot, right
}

// Keys returns a sorted snapshot.
func (t *Tree[V]) Keys() []string {
	if t.count == 0 {
		return nil
	}
	keys := make([]string, 0, t.count)
	for key := range t.All() {
		keys = append(keys, key)
	}
	return keys
}

// KeyPage returns up to limit sorted keys after skipping offset keys.
// Skip whole leaves by length. Copy into a separate slice so future tree
// mutations and caller writes cannot affect each other.
func (t *Tree[V]) KeyPage(offset, limit int) []string {
	if offset < 0 || offset >= t.count || limit <= 0 {
		return []string{}
	}
	keys := make([]string, min(limit, t.count-offset))
	copied := 0
	for n := t.findLeaf(""); copied < len(keys); n = n.next {
		if offset >= len(n.keys) {
			offset -= len(n.keys)
			continue
		}
		copied += copy(keys[copied:], n.keys[offset:])
		offset = 0
	}
	return keys
}

// From visits pairs in ascending order starting at the first key >= start.
func (t *Tree[V]) From(start string) iter.Seq2[string, V] {
	return t.scan(start, nil)
}

// All visits every pair in ascending order, including keys with arbitrary bytes.
func (t *Tree[V]) All() iter.Seq2[string, V] {
	return t.From("")
}

// Range visits pairs in [start, end] in ascending order. Reversed bounds are empty.
func (t *Tree[V]) Range(start, end string) iter.Seq2[string, V] {
	return t.scan(start, &end)
}

func (t *Tree[V]) scan(start string, end *string) iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		if end != nil && start > *end {
			return
		}
		n := t.findLeaf(start)
		if n == nil {
			return
		}
		i, _ := slices.BinarySearch(n.keys, start)
		for ; n != nil; n = n.next {
			for ; i < len(n.keys); i++ {
				key := n.keys[i]
				if (end != nil && key > *end) || !yield(key, n.values[i]) {
					return
				}
			}
			i = 0
		}
	}
}
