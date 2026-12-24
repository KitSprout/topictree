package main

import (
	"reflect"
	"testing"
)

// A merge keeps the other names and the related topics of both topics, each
// once; the topic that stays is not named, nor is a value the reader would
// report; the merged topic's own name stays in names: where one of them held
// it.
func TestMergeKeeps(t *testing.T) {
	c := catalogOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\nnames: [NAS, old]\nrelated: [raid]\n", "The NAS."},
		a2: {"topic", "slug: old\nunder: storage\nnames: [NAS, spare, café, nas]\nrelated: [nas, raid, vault, ghost, old]\nalso: [network]\n", "The old one."},
		a3: {"topic", "slug: raid\nunder: storage\n", "The array."},
		a4: {"topic", "slug: vault\nunder: storage\n", "The vault."},
		a5: {"topic", "slug: box\nunder: storage\nrelated: [boxes]\n", "A box."},
		b1: {"topic", "slug: boxes\nunder: storage\n", "Boxes."},
	}, nil)
	tree := c.indexed().topicTree()
	k := mergeKeeps(tree, tree.resolve("nas"), tree.resolve("old"))
	if want := []string{"NAS", "old", "spare"}; !reflect.DeepEqual(k.names, want) {
		t.Errorf("names: %v, want %v", k.names, want)
	}
	if want := []string{"raid", "vault"}; !reflect.DeepEqual(k.related, want) {
		t.Errorf("related: %v, want %v", k.related, want)
	}
	if want := []string{"network"}; !reflect.DeepEqual(k.also, want) {
		t.Errorf("also: %v, want %v", k.also, want)
	}
	// A top level the topic that stays hangs under already is not reported.
	k = mergeKeeps(tree, tree.resolve("raid"), tree.resolve("nas"))
	if len(k.also) != 0 {
		t.Errorf("also for the topic's own top level: %v", k.also)
	}
	// Related to the topic that goes is nothing left.
	k = mergeKeeps(tree, tree.resolve("box"), tree.resolve("boxes"))
	if len(k.related) != 0 {
		t.Errorf("related after boxes merged into box: %v", k.related)
	}
}

// The note on also: names the values, and its command carries --store where a
// machine has several stores.
func TestMergeAlsoNote(t *testing.T) {
	if got, want := mergeAlsoNote("old", "nas", nil, []string{"network"}), "note: old also reached network; if nas does: topictree topic update nas --also network </dev/null."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := mergeAlsoNote("old", "nas", []string{"storage"}, []string{"network", "home"}), "note: old also reached network, home; if nas does: topictree topic update nas --also storage,network,home </dev/null."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	if got, want := mergeAlsoNote("old", "nas", nil, []string{"network"}), "note: old also reached network; if nas does: topictree topic update --store shop nas --also network </dev/null."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
