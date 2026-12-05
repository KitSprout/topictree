package main

import (
	"fmt"
	"strings"
)

func (s *Settings) stateNeeds(state string) [][]string {
	for _, sv := range s.States {
		if sv.Value == state {
			return sv.Needs
		}
	}
	return nil
}

func (s *Settings) stateNeedsKey(state, key string) bool {
	for _, group := range s.stateNeeds(state) {
		if contains(group, key) {
			return true
		}
	}
	return false
}

func (s *Settings) missingStateNeeds(state string, pg *PageFile) [][]string {
	has := func(key string) bool {
		switch key {
		case "owner":
			return len(pg.Owner) > 0
		case "recheck":
			return realDate(pg.Recheck)
		case "blocked_by":
			return s.namesItem(pg.BlockedBy)
		default:
			fv := pg.FM.fields[key]
			return fv != nil && fv.State == "value"
		}
	}
	var missing [][]string
	for _, group := range s.stateNeeds(state) {
		found := false
		for _, key := range group {
			if has(key) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, group)
		}
	}
	return missing
}

func needsText(needs [][]string, word func(string) string) string {
	var groups []string
	for _, group := range needs {
		var labels []string
		for _, key := range group {
			labels = append(labels, word(key))
		}
		label := orWords(labels)
		if len(needs) > 1 && len(group) > 1 {
			label = "(" + label + ")"
		}
		groups = append(groups, label)
	}
	return andWords(groups)
}

func needName(key string) string {
	if key == "blocked_by" {
		return "blocked_by naming an item"
	}
	return key
}

func needFrontmatter(key string) string {
	if key == "recheck" {
		return "recheck: <yyyy>-<mm>-<dd>"
	}
	return key + ":"
}

func refuseMissingTaskNeeds(s *Settings, pg *PageFile, state string, adding bool) {
	missing := s.missingStateNeeds(state, pg)
	if len(missing) == 0 {
		return
	}
	prefix := "give it in the same command:"
	fix := needsText(missing, func(key string) string {
		switch key {
		case "owner":
			return "--set owner=<name>"
		case "recheck":
			return "--set recheck=<yyyy>-<mm>-<dd>"
		case "blocked_by":
			return "--set blocked_by=<item id>"
		}
		if !adding {
			prefix = "supply the missing fields:"
			return fmt.Sprintf("topictree update %s --set %s=<value> before changing state", pg.ID, key)
		}
		return fmt.Sprintf("--set %s=<value>", key)
	})
	die("the task is %s and has no %s. Fix: %s %s.\nNothing written.", state, needsText(missing, needName), prefix, fix)
}

// refuseSettingsNeeds names the tasks affected when a check-in changes the
// settings. The check uses the pages as the same check-in would leave them.
func refuseSettingsNeeds(after *Store, bad []Problem) {
	if len(after.Settings.Problems) != 0 {
		return
	}
	type need struct{ state, fields string }
	var order []need
	paths := map[need][]string{}
	for _, p := range bad {
		if p.Code != "page-needs" {
			continue
		}
		pg := after.Cat.indexed().pageAt(p.Path)
		if pg == nil {
			continue
		}
		state := pg.stateOrFirst(after.Settings)
		for _, group := range after.Settings.missingStateNeeds(state, pg) {
			n := need{state, orWords(group)}
			if len(paths[n]) == 0 {
				order = append(order, n)
			}
			if !contains(paths[n], p.Path) {
				paths[n] = append(paths[n], p.Path)
			}
		}
	}
	if len(order) == 0 {
		return
	}
	var lines []string
	for _, n := range order {
		lines = append(lines, fmt.Sprintf("%s in %s without %s: %s", countOf(len(paths[n]), "task"),
			n.state, n.fields, joinList(paths[n])))
	}
	die("the change would leave %s. Supply the missing values in the same checkin as topictree.yaml. Nothing written.", strings.Join(lines, "\n"))
}
