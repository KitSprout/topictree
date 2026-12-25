package main

import (
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// --add-related and --add-names put values after the list the call gives
// whole, or after the topic's own where it gives none, each value once.
func TestAddTo(t *testing.T) {
	own := []string{"a", "b"}
	for _, c := range []struct {
		name         string
		given        []string
		whole        bool
		added, wants []string
	}{
		{"own list first", nil, false, []string{"c"}, []string{"a", "b", "c"}},
		{"a value the topic has", nil, false, []string{"b", "c"}, []string{"a", "b", "c"}},
		{"the list given replaces the topic's own", []string{"x"}, true, []string{"c"}, []string{"x", "c"}},
		{"an empty list given, then added", nil, true, []string{"c"}, []string{"c"}},
		{"a value given and added", []string{"c"}, true, []string{"c", "d"}, []string{"c", "d"}},
	} {
		if got := addTo(own, c.given, c.whole, c.added); !reflect.DeepEqual(got, c.wants) {
			t.Errorf("%s: %v, want %v", c.name, got, c.wants)
		}
	}
	if !reflect.DeepEqual(own, []string{"a", "b"}) {
		t.Errorf("the topic's own list was changed: %v", own)
	}
}

// The refusal for a topic update that changes nothing names both new options,
// and a machine with several stores prints the command with its store.
func TestTopicUpdateChangesNothingNamesTheAddOptions(t *testing.T) {
	msg := topicUpdateNothing
	for _, want := range []string{"--add-related", "--add-names", "--related, --names, --add-related, --add-names or --set"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the refusal does not hold %q: %s", want, msg)
		}
	}
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	if got := storeCmds(msg); !strings.Contains(got, "topictree topic update --store shop %s changes nothing") {
		t.Errorf("a machine with several stores: %s", got)
	}
}

// topic add takes none of the add options.
func TestTopicAddRefusesTheAddOptions(t *testing.T) {
	for _, o := range topicAddOptions {
		if strings.HasPrefix(o, "--add-") {
			t.Errorf("topic add takes %s", o)
		}
	}
	got := strings.Join(topicOptions, " ")
	if !strings.Contains(got, "--names <n>,… --add-related <t>,… --add-names <n>,… --set") {
		t.Errorf("topic update's options: %s", got)
	}
}

// The forms of topic add and topic update that topictree settings prints name
// the options that help names, --set and --test apart: one list that did not
// follow the other would tell half of what the command takes.
func TestSettingsTopicFormsHoldTheOptionsOfHelp(t *testing.T) {
	option := regexp.MustCompile(`--[a-z][a-z-]*`)
	options := func(form string) string {
		var out []string
		for _, o := range option.FindAllString(form, -1) {
			if o != "--set" && o != "--test" {
				out = append(out, o)
			}
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	for _, cmd := range []string{"topic add ", "topic update "} {
		var help, settings string
		for _, e := range helpTable {
			for _, f := range e.Forms {
				if strings.HasPrefix(f, cmd) {
					help = f
				}
			}
		}
		for _, k := range recordKindText {
			for _, f := range k {
				if strings.HasPrefix(f, "topictree "+cmd) {
					settings = f
				}
			}
		}
		if help == "" || options(help) == "" || options(help) != options(settings) {
			t.Errorf("%s: help has %q, settings %q", cmd, options(help), options(settings))
		}
	}
}
