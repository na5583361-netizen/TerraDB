// Package kv provides an in-memory string key-value store.
package kv

import "github.com/na5583361-netizen/TerraDB/internal/bptree"

// Store holds values directly in the leaves for a single session. Its zero
// value is ready for use. File-backed databases store offsets instead.
type Store = bptree.Tree[string]
