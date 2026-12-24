package main

import (
	"reflect"
	"testing"
)

// A merge touches a key of the topic that stays only when the merged topic
// adds a value to it, or related: names one of the two topics; what a new
// record cannot hold is left out and said; where the topic that stays holds
// such a value itself, the key is left as it is.
func TestMergeKeeps(t *testing.T) {
	c := catalogOf(t, smallStore, map[string][3]string{
		a1:                         {"topic", "slug: nas\nunder: storage\nnames: [NAS, old]\nrelated: [raid]\n", "The NAS."},
		a2:                         {"topic", "slug: old\nunder: storage\nnames: [NAS, spare, café, nas, '[[pg]]', b@example.com]\nrelated: [nas, raid, vault, ghost, old]\nalso: [network, media]\n", "The old one."},
		a3:                         {"topic", "slug: raid\nunder: storage\n", "The array."},
		a4:                         {"topic", "slug: vault\nunder: storage\n", "The vault."},
		a5:                         {"topic", "slug: box\nunder: storage\nrelated: [boxes]\n", "A box."},
		b1:                         {"topic", "slug: boxes\nunder: storage\n", "Boxes."},
		b2:                         {"topic", "slug: bad\nunder: storage\nnames: [café, ok]\nrelated: [ghost]\n", "Unreadable values."},
		"20261111-090200-nas-00b3": {"topic", "slug: plain\nunder: storage\n", "No keys."},
		"20261111-090300-nas-00b4": {"topic", "slug: kid\nunder: old\n", "A child."},
	}, nil)
	tree := c.indexed().topicTree()
	pass := passes(c.S)
	node := tree.resolve
	k := mergeKeeps(tree, node("nas"), node("old"), pass)
	if want := []string{"NAS", "old", "spare", "b@example.com"}; !reflect.DeepEqual(k.names, want) {
		t.Errorf("names: %v, want %v", k.names, want)
	}
	if want := []string{"raid", "vault"}; !reflect.DeepEqual(k.related, want) || k.clearRelated || !k.left {
		t.Errorf("related: %v clear %v left %v, want %v, false, true", k.related, k.clearRelated, k.left, want)
	}
	if want := []string{"network"}; !reflect.DeepEqual(k.also, want) {
		t.Errorf("also (media is retired): %v, want %v", k.also, want)
	}
	// Personal data turned on later: the address is left out, and said.
	pass2 := passes(&Settings{Refuse: map[string]bool{"personal_data": true}})
	if k = mergeKeeps(tree, node("nas"), node("old"), pass2); contains(k.names, "b@example.com") || !k.left {
		t.Errorf("names with personal data on: %v left %v", k.names, k.left)
	}
	// The topic that stays holds unreadable values and the merged one has
	// none: nothing is touched, nothing is said.
	if k = mergeKeeps(tree, node("bad"), node("plain"), pass); !reflect.DeepEqual(k, mergeKept{}) {
		t.Errorf("nothing to merge into an unreadable topic: %+v", k)
	}
	// ...and the merged one adds a good name: the key stays as it is, and it
	// is said.
	if k = mergeKeeps(tree, node("bad"), node("nas"), pass); k.names != nil || k.related != nil || k.clearRelated || !k.left {
		t.Errorf("an unreadable topic keeps its keys: %+v", k)
	}
	// A top level the topic that stays hangs under already is not reported.
	if k = mergeKeeps(tree, node("raid"), node("nas"), pass); len(k.also) != 0 {
		t.Errorf("also for the topic's own top level: %v", k.also)
	}
	// A merge of a parent into its child: the child's top level is the
	// parent's.
	if k = mergeKeeps(tree, node("kid"), node("old"), pass); !reflect.DeepEqual(k.also, []string{"network"}) {
		t.Errorf("parent into child: also %v", k.also)
	}
	// related: that named the merged topic, and nothing else: cleared.
	if k = mergeKeeps(tree, node("box"), node("boxes"), pass); !k.clearRelated || k.related != nil || k.left {
		t.Errorf("box with boxes merged into it: %+v", k)
	}
	// Two topics without the keys: nothing.
	if k = mergeKeeps(tree, node("plain"), node("raid"), pass); !reflect.DeepEqual(k, mergeKept{}) {
		t.Errorf("no keys: %+v", k)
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
