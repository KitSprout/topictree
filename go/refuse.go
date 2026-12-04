package main

import (
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// A store's own refusals: refuse.allow lets built-in kinds through one
// by one, beside the two switches secrets and personal_data; refuse.add holds
// the store's own patterns, each a label and a regular expression, refused
// like the built-in ones and named by their label.

// storePatterns are the patterns of refuse.add in the settings read last.
// Each check runs after the settings of what it checks were read (loadStore
// reads them first), so it uses that side's patterns. storePatternsKey names
// them for the scan cache.
var (
	storePatterns    []pattern
	storePatternsKey string
	storeOverrides   map[string]bool // built-in kinds whose own pattern the store replaced
)

func setStorePatterns(ps []pattern) {
	storePatterns = ps
	storeOverrides = map[string]bool{}
	for _, p := range ps {
		if refusalKinds[p.label] {
			storeOverrides[p.label] = true
		}
	}
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.label + "\x1f" + p.re.String() + "\x1e")
	}
	storePatternsKey = b.String()
}

// storeKind gives the label of the first store pattern a line meets.
func storeKind(line string, allowed map[string]bool) string {
	for _, p := range storePatterns {
		if !allowed[p.label] && p.re.MatchString(line) {
			return p.label
		}
	}
	return ""
}

// storeSpans gives where a line meets the store's patterns.
func storeSpans(line string, allowed map[string]bool) (out []hit) {
	for _, p := range storePatterns {
		if allowed[p.label] {
			continue
		}
		for _, m := range p.re.FindAllStringIndex(line, -1) {
			if m[1] > m[0] {
				out = append(out, hit{start: m[0], end: m[1], label: p.label})
			}
		}
	}
	return out
}

// builtInKind gives a built-in kind as topictree names it, in any letter
// case; "" for none.
func builtInKind(x string) string {
	for k := range refusalKinds {
		if strings.EqualFold(k, strings.TrimSpace(x)) {
			return k
		}
	}
	return ""
}

// refusedKind says whether a kind is one a decision's allow: may name: a
// built-in kind, or a label of the store's own patterns.
func refusedKind(k string) bool {
	if refusalKinds[k] {
		return true
	}
	for _, p := range storePatterns {
		if p.label == k {
			return true
		}
	}
	return false
}

// refuseAllow reads refuse.allow: built-in kinds, as topictree names them.
func (l *loader) refuseAllow(v *yaml.Node) {
	items, ok := l.list(v, "refuse.allow", "nothing more is let through")
	if !ok {
		return
	}
	for _, it := range items {
		k := builtInKind(it.Value)
		if k == "" {
			l.add(it.Line, "value", "refuse.allow", it.Value, fixed("a kind topictree refuses"), fixed("one of: "+refusalKindList()), fixed("the entry is left out"))
			continue
		}
		if !contains(l.s.RefuseAllow, k) {
			l.s.RefuseAllow = append(l.s.RefuseAllow, k)
		}
	}
}

// refuseAdd reads refuse.add: entries of a label and a match.
func (l *loader) refuseAdd(v *yaml.Node) {
	const until = "the entry is left out"
	if v.Kind != yaml.SequenceNode {
		l.add(l.keyLine, "shape", "refuse.add", "a list", shapeOf(v), fixList, "no pattern of the store's own is used")
		return
	}
	seen := map[string]bool{}
	for _, item := range v.Content {
		if !l.forms(item) {
			continue
		}
		if item.Kind != yaml.MappingNode {
			l.add(item.Line, "shape", "an entry of refuse.add", "a map", shapeOf(item), "write label: and match: indented under the entry's dash", until)
			continue
		}
		l.s.RefuseLines[item.Line] = true
		var label, match string
		labelLine, matchLine := item.Line, item.Line
		l.each(item, "refuse.add", []string{"label", "match"}, false, func(key string, k, val *yaml.Node) {
			l.s.RefuseLines[k.Line], l.s.RefuseLines[val.Line] = true, true
			t, ok := l.text(val, "refuse.add's "+key, until)
			if !ok {
				return
			}
			if key == "label" {
				label, labelLine = strings.TrimSpace(t), val.Line
			} else {
				match, matchLine = t, val.Line
			}
		})
		builtIn := builtInKind(label)
		if builtIn != "" {
			label = builtIn // a built-in kind, spelled as topictree reports it
		}
		switch {
		case label == "":
			l.add(item.Line, "refuse-entry", fixed("label"))
			continue
		case seen[strings.ToLower(label)]:
			l.add(labelLine, "refuse-label", label, fixed("given to an earlier entry"))
			continue
		case match == "" && builtIn != "":
			// The built-in kind alone: turned on where its group is off.
			seen[strings.ToLower(label)] = true
			l.refuseAt[label] = labelLine
			l.s.RefuseOn = append(l.s.RefuseOn, label)
			continue
		case match == "":
			l.add(item.Line, "refuse-entry", fixed("match"))
			continue
		}
		re, err := regexp.Compile(match)
		if err != nil {
			l.add(matchLine, "refuse-match", label, fixed(strings.TrimPrefix(err.Error(), "error parsing regexp: ")))
			continue
		}
		if re.MatchString("") {
			l.add(matchLine, "refuse-match", label, fixed("it matches an empty line, so it would refuse every line"))
			continue
		}
		seen[strings.ToLower(label)] = true
		l.s.RefuseAdd = append(l.s.RefuseAdd, pattern{label: label, re: re})
		if builtIn != "" {
			// A built-in kind's own pattern, overridden: refused by this one
			// alone, whatever its group says.
			l.refuseAt[label] = labelLine
			l.s.RefuseOn = append(l.s.RefuseOn, label)
		}
	}
}

// patternLabels gives the labels of patterns.
func patternLabels(ps []pattern) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.label)
	}
	return out
}

// refuseBoth leaves out an add entry for a built-in kind that refuse.allow
// lets through as well: the two say opposite things, whatever their order.
func (l *loader) refuseBoth() {
	for _, k := range append([]string{}, l.s.RefuseOn...) {
		if !contains(l.s.RefuseAllow, k) {
			continue
		}
		l.add(l.refuseAt[k], "refuse-both", k)
		l.s.RefuseOn = without(l.s.RefuseOn, k)
		var kept []pattern
		for _, p := range l.s.RefuseAdd {
			if p.label != k {
				kept = append(kept, p)
			}
		}
		l.s.RefuseAdd = kept
	}
}

// without gives a list without one value.
func without(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// refusedKindList names every kind a decision's allow: may name.
func refusedKindList() string {
	ks := strings.Split(refusalKindList(), ", ")
	for _, p := range storePatterns {
		ks = append(ks, p.label)
	}
	sort.Strings(ks)
	return strings.Join(ks, ", ")
}
