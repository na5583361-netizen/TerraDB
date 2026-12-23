// Package kv provides an in-memory string key-value store.
package kv

import (
	"maps"
	"slices"
)

// Store holds data for a single session. Its zero value is ready for use.
type Store struct {
	data map[string]string
}

// Set inserts a key or replaces its current value.
func (s *Store) Set(key, value string) {
	if s.data == nil {
		s.data = make(map[string]string)
	}
	s.data[key] = value
}

// Get returns the value and whether the key exists.
func (s *Store) Get(key string) (string, bool) {
	value, ok := s.data[key]
	return value, ok
}

// Delete reports whether it removed an existing key.
func (s *Store) Delete(key string) bool {
	if !s.Exists(key) {
		return false
	}
	delete(s.data, key)
	return true
}

// Exists reports whether the key is present, even if its value is empty.
func (s *Store) Exists(key string) bool {
	_, ok := s.data[key]
	return ok
}

// Keys returns a snapshot sorted in Go string order.
func (s *Store) Keys() []string {
	return slices.Sorted(maps.Keys(s.data))
}

// Count returns the number of distinct keys.
func (s *Store) Count() int {
	return len(s.data)
}
