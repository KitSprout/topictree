package main

import (
	"strings"
	"testing"
)

// How a stored record's problem is repaired: by a later record that replaces
// the value (a refile, a topic record), or only by a change
// of the file itself. One row per problem and key; where the record's kind
// decides, one per kind. The rows were written before the code.

const wantFileRoute = " A change of the file itself is a repair: topictree repair <id or path>, with the whole corrected file on stdin, proposes it for the user's confirmation."

var routeRows = []struct {
	code string
	args []any // the arguments the problem is raised with, as far as its key needs them
	kind string
	want string // refile, topic or file
}{
	// the file and its header
	{"rec-not-plain", nil, "", "file"},
	{"rec-too-large", nil, "", "file"},
	{"rec-path", nil, "", "file"},
	{"rec-no-header", nil, "", "file"},
	{"rec-open-header", nil, "", "file"},
	{"rec-yaml", nil, "", "file"},
	{"rec-header-form", nil, "", "file"},
	// what the record is
	{"rec-no-kind", nil, "", "file"},
	{"rec-kind", nil, "", "file"},
	{"rec-todo3", nil, "", "file"},
	{"rec-no-id", nil, "", "file"},
	{"rec-id", nil, "", "file"},
	{"rec-id-file", nil, "note", "file"},
	{"rec-id-twice", nil, "note", "file"},
	{"rec-time", nil, "note", "file"},
	{"rec-id-time", nil, "note", "file"},
	{"rec-folder", nil, "note", "file"},
	{"rec-host", nil, "note", "file"},
	{"rec-id-host", nil, "note", "file"},
	{"rec-test", nil, "note", "file"},
	{"rec-test-target", nil, "fix", "file"},
	// keys and texts
	{"rec-missing", []any{fixed("topic")}, "decision", "refile"},
	{"rec-missing", []any{fixed("topic")}, "note", "refile"},
	{"rec-missing", []any{fixed("topic")}, "change", "file"},
	{"rec-missing", []any{fixed("topic")}, "refile", "file"},
	{"rec-missing", []any{fixed("under")}, "topic", "topic"},
	{"rec-missing", []any{fixed("ref")}, "fix", "file"},
	{"rec-missing", []any{fixed("ref")}, "refile", "file"},
	{"rec-missing", []any{fixed("slug")}, "topic", "file"},
	{"rec-missing", []any{fixed("page")}, "change", "file"},
	{"rec-missing", []any{fixed("time")}, "note", "file"},
	{"rec-missing", []any{fixed("host")}, "note", "file"},
	{"rec-unknown-key", []any{"colour"}, "note", "file"},
	{"rec-shape", []any{fixed("topic")}, "note", "refile"},
	{"rec-shape", []any{fixed("also")}, "decision", "refile"},
	{"rec-shape", []any{"an entry of also"}, "note", "refile"},
	{"rec-shape", []any{fixed("under")}, "topic", "topic"},
	{"rec-shape", []any{fixed("ref")}, "fix", "file"},
	{"rec-shape", []any{fixed("room")}, "note", "file"},   // a store's field on a record nothing replaces
	{"rec-shape", []any{fixed("room")}, "topic", "topic"}, // a store's field on a topic
	{"rec-no-text", nil, "topic", "topic"},
	{"rec-no-text", nil, "note", "file"},
	{"rec-no-statement", nil, "decision", "file"},
	{"rec-sections", nil, "decision", "file"},
	{"rec-both", nil, "decision", "file"},
	{"rec-allow", nil, "decision", "file"},
	{"rec-page-name", nil, "change", "file"},
	{"rec-op", nil, "change", "file"},
	{"rec-op", nil, "topic", "file"},
	{"rec-from-op", nil, "topic", "file"},
	{"rec-clear", nil, "refile", "file"},
	{"rec-clear-set", nil, "topic", "file"},
	{"rec-topic-lines", nil, "topic", "topic"},
	// topics and the tree
	{"rec-topic-list", nil, "note", "refile"},
	{"rec-link", []any{fixed("topic")}, "decision", "refile"},
	{"rec-link", []any{fixed("also")}, "note", "refile"},
	{"rec-link", []any{fixed("detail")}, "decision", "refile"},
	{"rec-link", []any{fixed("topic")}, "change", "file"},
	{"rec-link", []any{fixed("topic")}, "refile", "file"},
	{"rec-link", []any{fixed("under")}, "topic", "topic"},
	{"rec-link", []any{fixed("also")}, "topic", "topic"},
	{"rec-node", []any{fixed("topic")}, "note", "refile"},
	{"rec-node", []any{fixed("also")}, "decision", "refile"},
	{"rec-node", []any{fixed("detail")}, "note", "refile"},
	{"rec-node", []any{fixed("topic")}, "change", "file"},
	{"rec-node", []any{fixed("topic")}, "refile", "file"},
	{"rec-node", []any{fixed("also")}, "refile", "file"},
	{"rec-node", []any{fixed("under")}, "topic", "topic"},
	{"rec-node", []any{fixed("also")}, "topic", "topic"},
	{"rec-node", []any{fixed("related")}, "topic", "topic"},
	{"rec-from", nil, "topic", "file"},
	{"rec-detail-off", nil, "note", "file"},
	{"rec-detail-off", nil, "refile", "file"},
	{"rec-detail-child", nil, "note", "refile"},
	{"rec-detail-child", nil, "refile", "file"},
	{"rec-topic-level", nil, "note", "refile"},
	{"rec-topic-level", nil, "change", "file"},
	{"rec-also-top", nil, "topic", "topic"},
	{"rec-names", nil, "topic", "topic"},
	{"rec-slug", nil, "topic", "file"},
	{"rec-cycle", nil, "topic", "topic"},
	{"rec-under-level", nil, "topic", "topic"},
	{"rec-name-twice", nil, "topic", "file"},
	// pointers, states and values
	{"rec-ref", []any{fixed("ref")}, "fix", "file"},
	{"rec-ref", []any{fixed("ref")}, "refile", "file"},
	{"rec-ref", []any{fixed("replaces")}, "decision", "file"},
	{"rec-ref", []any{fixed("amends")}, "decision", "file"},
	{"rec-ref-form", []any{fixed("ref")}, "fix", "file"},
	{"rec-ref-kind", []any{fixed("ref")}, "fix", "file"},
	{"rec-ref-kind", []any{fixed("replaces")}, "decision", "file"},
	{"rec-list-value", []any{fixed("room")}, "note", "file"},
	{"rec-list-value", []any{fixed("room")}, "topic", "topic"},
	{"rec-number", []any{fixed("hour")}, "note", "file"},
	{"rec-number", []any{fixed("hour")}, "topic", "topic"},
	{"rec-serial", []any{fixed("q")}, "note", "file"},
	{"rec-serial", []any{fixed("q")}, "topic", "topic"},
	{"rec-serial-twice", []any{fixed("q")}, "note", "file"},
	{"rec-range", []any{fixed("hour")}, "note", "file"},
	{"rec-date", []any{fixed("due")}, "note", "file"},
	{"rec-clock", []any{fixed("start")}, "note", "file"},
	{"rec-url", []any{fixed("link")}, "note", "file"},
	{"rec-one", []any{fixed("room")}, "note", "file"},
	{"rec-one", []any{fixed("room")}, "topic", "topic"},
	{"rec-required", []any{fixed("room")}, "note", "file"},
	{"rec-required", []any{fixed("room")}, "topic", "topic"},
	// blocked_by is a task page's (format 3): a page's problem, repaired in its file
	{"rec-blocked", nil, "", "file"},
	{"rec-ref-page", []any{fixed("blocked_by")}, "", "file"},
	{"rec-derived", []any{fixed("blocked_by")}, "", "file"},
	{"rec-derived-minute", []any{fixed("blocked_by")}, "", "file"},
	{"rec-derived-anchor", []any{fixed("blocked_by")}, "", "file"},
	{"rec-more", nil, "note", "file"},
	{"state-need-key", []any{fixed("states.todo.needs"), "source"}, "", "file"},
	{pageTopicDisallowed, []any{fixed("journal"), fixed("also")}, "journal", "file"},
}

func TestRoutes(t *testing.T) {
	for _, row := range routeRows {
		key := problemKey(row.code, row.args)
		if got := routeOfProblem(row.code, row.kind, key); got != row.want {
			t.Errorf("%s %v on a %s record (key %q): route %s, want %s", row.code, row.args, row.kind, key, got, row.want)
		}
	}
}

// Every problem of a record has a row, so a new one cannot be added without
// saying how it is repaired.
func TestRoutesNameEveryRecordProblem(t *testing.T) {
	has := map[string]bool{}
	for _, row := range routeRows {
		has[row.code] = true
		if _, ok := problemText[row.code]; !ok {
			t.Errorf("the rows name %s, which is no problem", row.code)
		}
	}
	for code := range problemText {
		if strings.HasPrefix(code, "rec-") && !has[code] {
			t.Errorf("no row says how %s is repaired", code)
		}
	}
}

// The sentence that ends a stored record problem's Fix.
func TestRepairRouteSentences(t *testing.T) {
	const id = "20261115-100000-nas-d007"
	later := " A later record does it: topictree "
	rows := []struct {
		kind, id, ref, slug, key string
		want                     string
	}{
		{"note", id, "", "", "topic", later + "refile " + id + "."},
		{"decision", id, "", "", "also", later + "refile " + id + "."},
		{"topic", id, "", "printer", "under", later + "topic update printer."},
		{"topic", id, "", "Bad_Slug", "under", wantFileRoute},
		{"topic", id, "", "", "also", wantFileRoute},
		{"note", id, "", "", "room", wantFileRoute},
		{"note", "", "", "", "topic", wantFileRoute}, // a file whose id cannot be read
		{"", "", "", "", "", wantFileRoute},
	}
	for _, row := range rows {
		if got := repairRoute(row.kind, row.id, row.ref, row.slug, row.key); got != row.want {
			t.Errorf("repairRoute(%q, %q, %q, %q, %q) = %q, want %q", row.kind, row.id, row.ref, row.slug, row.key, got, row.want)
		}
	}
}

func TestRouteCommandsFileAsks(t *testing.T) {
	s := settings3(t)
	if s.Commands != "commands.yaml" || s.CommandsPath() != "commands.yaml" {
		t.Fatalf("commands file default = %q, path = %q", s.Commands, s.CommandsPath())
	}
	if route, kind := s.pathRoute("commands.yaml", false); route != "ask" || kind != "commands" {
		t.Errorf("default commands file route = %s (%s)", route, kind)
	}
	for _, route := range []string{"main", "pr", "refused"} {
		t.Run(route, func(t *testing.T) {
			s := load(t, head3+"paths:\n  'config/': {route: "+route+"}\ncommands: config/verbs.yaml\n")
			if s.CommandsPath() != "config/verbs.yaml" || len(s.Problems) != 0 {
				t.Fatalf("custom commands path = %q, problems: %v", s.CommandsPath(), s.Problems)
			}
			want := route
			if want == "main" {
				want = "ask"
			}
			if got, _ := s.pathRoute("config/verbs.yaml", false); got != want {
				t.Errorf("custom commands file route = %s, want %s", got, want)
			}
			if got, _ := s.pathRoute("commands.yaml", false); got != "" {
				t.Errorf("unused default path has route %s", got)
			}
		})
	}
}

func TestRouteCommandsPointerMove(t *testing.T) {
	before := load(t, head3+"commands: config/old.yaml\n")
	after := load(t, head3+"commands: config/new.yaml\n")
	routes := routing{sides: []*Settings{before, after}, own: func(string) bool { return false }}
	for _, path := range []string{"config/old.yaml", "config/new.yaml"} {
		if h := routes.holds(fileOp{op: "change", path: path}); h == nil || h.class != "ask" || h.kind != "commands" {
			t.Errorf("%s route = %+v, want ask from commands", path, h)
		}
	}
	if h := routes.holds(fileOp{op: "change", path: settingsFile}); h == nil || h.class != "ask" || h.kind != "settings" {
		t.Errorf("pointer change route = %+v, want ask from settings", h)
	}
}
