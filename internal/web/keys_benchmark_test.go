package web

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// Measure the operation after readObject and before response encoding.
// Use the real request fields and check against the sorted input independently
// of the tree's traversal and pagination.
func BenchmarkKeyList(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		var db storage.DB
		s := session{exec: executor.NewSession(&db)}
		keys := make([]string, n)
		var matches []string
		for i := range keys {
			keys[i] = fmt.Sprintf("sensor:%05d", i)
			if strings.Contains(keys[i], "7") {
				matches = append(matches, keys[i])
			}
		}
		for _, i := range rand.New(rand.NewPCG(12, 1)).Perm(n) {
			if err := db.Set(keys[i], "sample"); err != nil {
				b.Fatal(err)
			}
		}
		for _, tc := range []struct {
			name, request string
			want          []string
			total         int
		}{
			{"First", `{"offset":0,"limit":25}`, keys[:25], n},
			{"Last", fmt.Sprintf(`{"offset":%d,"limit":25}`, n-25), keys[n-25:], n},
			{"Range", fmt.Sprintf(`{"offset":0,"limit":25,"search":"","start":%q,"end":%q}`, keys[n-50], keys[n-1]), keys[n-50 : n-25], 50},
			{"Search", `{"offset":25,"limit":25,"search":"7","start":"","end":""}`, matches[25:50], len(matches)},
		} {
			b.Run(fmt.Sprintf("N=%d/%s", n, tc.name), func(b *testing.B) {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal([]byte(tc.request), &fields); err != nil {
					b.Fatal(err)
				}
				got, err := s.execute("kv/list", fields)
				if err != nil || !reflect.DeepEqual(got, map[string]any{"keys": tc.want, "total": tc.total}) {
					b.Fatalf("unexpected page: %v, %v", got, err)
				}
				for b.Loop() {
					if _, err := s.execute("kv/list", fields); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		s.exec.Close()
		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

// Isolate encoding a fixed first-page response, including transaction metadata.
func BenchmarkKeyListJSON(b *testing.B) {
	keys := make([]string, 25)
	for i := range keys {
		keys[i] = fmt.Sprintf("sensor:%05d", i)
	}
	r := reply{
		Data:        map[string]any{"keys": keys, "total": 10000},
		Transaction: &transaction{ExpiresAt: time.Unix(1800000000, 123456789).UTC()},
	}
	var body []byte
	var err error
	for b.Loop() {
		body, err = json.Marshal(r)
		if err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(body)), "bytes/reply")
}
