package main

import (
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The equivalence tests hold a fast path to the whole store's answer over the
// example stores, many variants of each and random changes. By default they
// run a fixed sample: the stores of tests/stores and a few case stores, each
// kind of variant once or twice on each store, and fewer random steps.
// TT_FULL_TESTS=1 runs every example store, every variant and every step.
var fullTests = os.Getenv("TT_FULL_TESTS") == "1"

// sampledNames are the example stores of the sample, under tests/: among
// them they hold pages of every kind with and without problems, tasks with
// numbers and children, list fields, a tree three levels deep, records of
// every kind and their problems, a decision replaced, one that amends, a
// refile and a fix.
var sampledNames = []string{
	"stores/home", "stores/pages", "stores/todos", "stores/work",
	"cases/r03-identity/store", "cases/r04-keys/store", "cases/r05-topics/store", "cases/r06-pointers-states/store",
	"cases/p08-list-problems/store", "cases/fb54-close-parent-with-open-child/store",
}

// sampledStores are the example stores an equivalence test runs on: every
// one in full mode, else those of sampledNames.
func sampledStores(t *testing.T) []string {
	t.Helper()
	all := fixtureStores(t)
	if fullTests {
		return all
	}
	var out []string
	for _, name := range sampledNames {
		found := false
		for _, d := range all {
			if strings.HasSuffix(filepath.ToSlash(d), "/tests/"+name) {
				out, found = append(out, d), true
			}
		}
		if !found {
			t.Fatalf("the sampled store %s is not among the example stores", name)
		}
	}
	return out
}

// sampled gives the full count in full mode, else the sample's.
func sampled(full, sample int) int {
	if fullTests {
		return full
	}
	return sample
}

// storeSeed seeds a store's random choices by its name under tests/, so that
// they do not depend on where the repository lies.
func storeSeed(d string) int64 {
	name := filepath.ToSlash(d)
	if i := strings.LastIndex(name, "/tests/"); i >= 0 {
		name = name[i:]
	}
	h := fnv.New64a()
	h.Write([]byte(name))
	return int64(h.Sum64() >> 1)
}

// variants picks the variants an equivalence test tries: in full mode every
// one, else of each kind at most per on a store, on the first stores that
// offer the kind and, for every > 0, on every few stores after, which stores
// depending on the kind, so that each kind is tried on stores spread over
// the sample.
type variants struct {
	per, first, every int
	at                int // the store, counted from 1
	onStore           map[string]int
	tried             map[string]int
}

func newVariants(per, first, every int) *variants {
	return &variants{per: per, first: first, every: every, onStore: map[string]int{}, tried: map[string]int{}}
}

// store begins the next store.
func (v *variants) store() {
	v.at++
	v.onStore = map[string]int{}
}

// wants says whether a variant of one of these kinds would be tried on this
// store, so that a store none is tried on is not set up.
func (v *variants) wants(kinds ...string) bool {
	for _, k := range kinds {
		if v.would(k) {
			return true
		}
	}
	return false
}

func (v *variants) would(kind string) bool {
	if fullTests {
		return true
	}
	if v.onStore[kind] >= v.per {
		return false
	}
	if v.tried[kind] < v.first {
		return true
	}
	if v.every <= 0 {
		return false
	}
	h := fnv.New32a()
	h.Write([]byte(kind))
	return (v.at+int(h.Sum32()%uint32(v.every)))%v.every == 0
}

// take says whether a variant of this kind is tried, and counts it if so.
func (v *variants) take(kind string) bool {
	if !v.would(kind) {
		return false
	}
	v.onStore[kind]++
	v.tried[kind]++
	return true
}
