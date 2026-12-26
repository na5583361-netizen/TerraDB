package kv

import (
	"slices"
	"strings"
	"testing"
)

func TestEmptyStore(t *testing.T) {
	var store Store
	if got := store.Count(); got != 0 {
		t.Fatalf("Count() = %d, want 0", got)
	}
	if got := store.Keys(); len(got) != 0 {
		t.Fatalf("Keys() = %q, want no keys", got)
	}
	if value, ok := store.Get("missing"); ok || value != "" {
		t.Fatalf("Get(missing) = (%q, %t), want an absent key", value, ok)
	}
	if store.Exists("missing") || store.Delete("missing") {
		t.Fatal("missing key reported as present")
	}
}

func TestSetOverwriteDelete(t *testing.T) {
	var store Store
	const key = "挨拶"
	for _, value := range []string{"こんにちは 世界", "", "おはよう"} {
		store.Set(key, value)
		if got, ok := store.Get(key); !ok || got != value {
			t.Fatalf("Get(%q) = (%q, %t), want (%q, true)", key, got, ok, value)
		}
		if !store.Exists(key) || store.Count() != 1 {
			t.Fatalf("expected exactly one key %q after Set", key)
		}
	}
	if !store.Delete(key) || store.Delete(key) {
		t.Fatal("only the first deletion should succeed")
	}
	if _, ok := store.Get(key); ok || store.Exists(key) || store.Count() != 0 {
		t.Fatal("deleted key still present")
	}
}

func TestKeys(t *testing.T) {
	var store Store
	for _, key := range []string{"猫", "b", "A", "あ", "a", "b"} {
		store.Set(key, "value")
	}
	before := store.Keys()
	store.Delete("a")
	if want := []string{"A", "a", "b", "あ", "猫"}; !slices.Equal(before, want) {
		t.Fatalf("original Keys() = %q, want %q", before, want)
	}
	if got, want := store.Keys(), []string{"A", "b", "あ", "猫"}; !slices.Equal(got, want) {
		t.Fatalf("Keys() after deletion = %q, want %q", got, want)
	}
}

func TestIndependentStores(t *testing.T) {
	var first, second Store
	value := strings.Repeat("長い値", 10000)
	first.Set("key", value)
	second.Set("key", "short")
	if got, ok := first.Get("key"); !ok || got != value {
		t.Fatal("first store lost its long value")
	}
	if got, ok := second.Get("key"); !ok || got != "short" {
		t.Fatalf("second store Get(key) = (%q, %t), want (short, true)", got, ok)
	}
}
