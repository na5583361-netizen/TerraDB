package bptree

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

type entry struct {
	key    string
	offset int64
}

type index struct {
	name string
	get  func(string) (int64, bool)
	scan func([]entry, string, string) []entry
}

const datasetSize = 10000

func sensor(i int) string { return fmt.Sprintf("sensor:%05d", i) }

// Insert the same shuffled pairs into all three indexes. The slice and map
// must sort their matches to return the same ordered result as the tree.
func indexes() []index {
	var tree Tree[int64]
	table := make(map[string]int64, datasetSize)
	rows := make([]entry, datasetSize)
	rng := rand.New(rand.NewPCG(4, 1))
	for i, id := range rng.Perm(datasetSize) {
		key, offset := sensor(id), int64(i*32+6)
		rows[i] = entry{key, offset}
		table[key] = offset
		tree.Set(key, offset)
	}
	byKey := func(a, b entry) int { return strings.Compare(a.key, b.key) }
	return []index{
		{"Linear", func(key string) (int64, bool) {
			for _, row := range rows {
				if row.key == key {
					return row.offset, true
				}
			}
			return 0, false
		}, func(dst []entry, start, end string) []entry {
			for _, row := range rows {
				if start <= row.key && row.key <= end {
					dst = append(dst, row)
				}
			}
			slices.SortFunc(dst, byKey)
			return dst
		}},
		{"Map", func(key string) (int64, bool) {
			offset, found := table[key]
			return offset, found
		}, func(dst []entry, start, end string) []entry {
			for key, offset := range table {
				if start <= key && key <= end {
					dst = append(dst, entry{key, offset})
				}
			}
			slices.SortFunc(dst, byKey)
			return dst
		}},
		{"BPlusTree", tree.Get, func(dst []entry, start, end string) []entry {
			for key, offset := range tree.Range(start, end) {
				dst = append(dst, entry{key, offset})
			}
			return dst
		}},
	}
}

func BenchmarkExact(b *testing.B) {
	rng := rand.New(rand.NewPCG(4, 2))
	queries := make([]string, 1024)
	for i := range queries {
		// Alternate hits and misses, keeping the string length constant.
		queries[i] = sensor(rng.IntN(datasetSize) + (i%2)*datasetSize)
	}
	for _, idx := range indexes() {
		b.Run(idx.name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				idx.get(queries[i%len(queries)])
				i++
			}
		})
	}
}

func BenchmarkRange(b *testing.B) {
	all := indexes()
	for _, width := range []int{10, 1000} {
		rng := rand.New(rand.NewPCG(4, 3))
		queries := make([][2]string, 1024)
		for i := range queries {
			first := rng.IntN(datasetSize - width + 1)
			queries[i] = [2]string{sensor(first), sensor(first + width - 1)}
		}
		for _, idx := range all {
			b.Run(fmt.Sprintf("K=%d/%s", width, idx.name), func(b *testing.B) {
				dst := make([]entry, 0, width)
				i := 0
				for b.Loop() {
					q := queries[i%len(queries)]
					dst = idx.scan(dst[:0], q[0], q[1])
					i++
				}
			})
		}
	}
}

func TestBenchmarkIndexesAgree(t *testing.T) {
	all := indexes()
	for _, idx := range all[1:] {
		for _, key := range []string{sensor(0), sensor(56), sensor(datasetSize)} {
			got, ok := idx.get(key)
			if want, found := all[0].get(key); got != want || ok != found {
				t.Fatalf("%s exact lookup differs for %s", idx.name, key)
			}
		}
		for _, width := range []int{10, 1000} {
			start, end := sensor(127), sensor(126+width)
			want := all[0].scan(nil, start, end)
			if got := idx.scan(nil, start, end); len(got) != width || !slices.Equal(got, want) {
				t.Fatalf("%s range differs for %d entries", idx.name, width)
			}
		}
	}
}
