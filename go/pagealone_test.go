package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// wholePage reads a page by reading the whole store with the page's content
// laid over it: what pageAlone must give.
func wholePage(base source, p, content string) *PageFile {
	after := loadStore(overlay(base, p, []byte(content)))
	if after.Cat == nil {
		return nil
	}
	for _, pg := range after.Cat.Pages {
		if pg.Path == p {
			return pg
		}
	}
	return nil
}

// pageSummary writes out what a page as read holds, for comparing two reads.
func pageSummary(pg *PageFile) string {
	if pg == nil {
		return "no page"
	}
	var b strings.Builder
	nodes := func(ns []*TreeNode) string {
		var out []string
		for _, n := range ns {
			out = append(out, n.Name)
		}
		return strings.Join(out, ",")
	}
	place := func(p *placing) string {
		if p == nil {
			return "nowhere"
		}
		topic := ""
		if p.topic != nil {
			topic = p.topic.Name
		}
		return fmt.Sprintf("%q %q %v %s %v %v %s %v", p.topicRaw, topic, p.also, nodes(p.alsoAt), p.alsoBad, p.detail, nodes(p.detailAt), p.detBad)
	}
	problems := func(ps []Problem) string {
		var out []string
		for _, p := range ps {
			out = append(out, fmt.Sprintf("%s:%d %s %q %q %q %v %s", p.Path, p.Line, p.Code, p.Msg, p.Fix, p.WriteFix, p.Stops, p.Key))
		}
		return strings.Join(out, "; ")
	}
	fields := func(fs []*FieldValue) string {
		var out []string
		for _, f := range fs {
			if f == nil {
				out = append(out, "nil")
				continue
			}
			name := ""
			if f.Field != nil {
				name = f.Field.Name
			}
			out = append(out, fmt.Sprintf("%s=%s %q %v %q %v %d", name, f.State, f.One, f.Many, f.RawOne, f.RawMany, f.Line))
		}
		return strings.Join(out, ", ")
	}
	fmt.Fprintf(&b, "page %s kind %s id %q held %q date %q title %q\n", pg.Path, pg.Kind.Name, pg.ID, pg.held, pg.Date, pg.Title)
	fmt.Fprintf(&b, "state %q %q owner %v recheck %q blocked %q at %d %d %d broken %v onPath %v %q %q body %d lines %d\n",
		pg.State, pg.StateLine, pg.Owner, pg.Recheck, pg.BlockedBy, pg.recheckAt, pg.blockedAt, pg.stAt, pg.broken, pg.onPath, pg.pathDate, pg.badDate, pg.Body, len(pg.Lines))
	fmt.Fprintf(&b, "place %s\nproblems %s\n", place(pg.place), problems(pg.FM.Problems))
	var keys []string
	for k := range pg.FM.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := pg.FM.Header[k]
		fmt.Fprintf(&b, "header %s %q %q %v %v\n", k, h.Shape, h.Text, h.Items, h.Empty)
	}
	for _, it := range pg.items {
		parent := ""
		if it.parentBox != nil {
			parent = it.parentBox.ID
		}
		fmt.Fprintf(&b, "item %s %q %v %q %q %q %q %q %q %v %d %d %q %v %v %q %q %s %q %s %v %q %q %v %q %q\n  fields %s\n  problems %s\n  text %q %v %v\n",
			it.Part, it.ID, it.IDStable, it.Path, it.Date, it.ParentID, it.Fingerprint, it.Anchor, it.Head, it.Invalid, it.Pos, it.Depth, it.Mark,
			it.Todo, it.AfterClose, it.key, parent, it.Kind, place(it.Place), nodes(it.Reach), it.Inherited, it.State, it.Category, it.Owner, it.Recheck, it.BlockedBy,
			fields(it.Fields), problems(it.Problems), it.Text, it.Test, it.ReplacedBy)
	}
	return b.String()
}

// fixtureStores are the example stores of the tests and of the cases that
// hold a topictree.yaml.
func fixtureStores(t *testing.T) []string {
	var out []string
	for _, pattern := range []string{"../tests/stores/*", "../tests/cases/*/store"} {
		dirs, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range dirs {
			if _, err := os.Stat(filepath.Join(d, settingsFile)); err == nil {
				abs, err := filepath.Abs(d)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, abs)
			}
		}
	}
	return out
}

// committedCopy copies a folder into a new repository and commits it. The
// repository is made once a run, with the store's index built and kept in it,
// and copied whole each time it is asked for.
func committedCopy(t *testing.T, from string) string {
	t.Helper()
	made := committedCopies[from]
	if made == "" {
		made = filepath.Join(copiesAt, strconv.Itoa(len(committedCopies)))
		if err := copyTree(from, made); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "store", "--no-verify"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = made
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		// The index each copy finds kept at its commit, as a later call
		// finds the one an earlier call built.
		t.Chdir(made)
		ixAt = map[string]*ixStore{}
		head, err := git("rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		if base, err := treeSource(head); err == nil {
			sideAt(base)
		}
		committedCopies[from], copiedHeads[from] = made, head
	}
	dir := t.TempDir()
	if err := copyTree(made, dir); err != nil {
		t.Fatal(err)
	}
	// Each copy holds the same commit: the indexes this process kept of
	// another copy's are not this one's.
	ixAt = map[string]*ixStore{}
	return dir
}

// copyAt makes a committed copy of an example store, works in it, and gives
// its commit's tree. Every copy holds the same commit, which is listed once a
// run.
func copyAt(t *testing.T, from string) (string, *gitSource) {
	t.Helper()
	dir := committedCopy(t, from)
	t.Chdir(dir)
	base, err := treeSource(copiedHeads[from])
	if err != nil {
		t.Fatal(err)
	}
	return dir, base
}

// copyTree copies a folder's files and folders into another.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dest := filepath.Join(to, rel)
		info, err := e.Info()
		if err != nil {
			return err
		}
		switch {
		case e.IsDir():
			return os.MkdirAll(dest, info.Mode().Perm()|0o700)
		case e.Type()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, dest)
		case e.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, b, info.Mode().Perm())
		}
		return nil
	})
}

// copiesAt is where committedCopy keeps the repositories it made, by the
// folder each was made of.
var (
	copiesAt        string
	committedCopies = map[string]string{}
	copiedHeads     = map[string]string{} // the commit of each, by the folder it was made of
)

// withKey puts a frontmatter line first in a page's frontmatter, or gives
// the page a frontmatter that holds it.
func withKey(content, line string) string {
	if strings.HasPrefix(content, "---\n") {
		return "---\n" + line + "\n" + content[4:]
	}
	return "---\n" + line + "\n---\n" + content
}

// withoutKey drops a top-level frontmatter key's line.
func withoutKey(content, key string) string {
	var out []string
	for _, l := range strings.Split(content, "\n") {
		if !strings.HasPrefix(l, key+":") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// A page read alone is the page that reading the whole store with its content
// gives: unchanged, changed in its text, holding another file's id, naming
// items and tasks, holding another page's serial value, and copied to a path
// before or after its own.
func TestPageAloneIsTheWholeRead(t *testing.T) {
	stores := sampledStores(t)
	if len(stores) < 10 {
		t.Fatalf("only %d example stores found", len(stores))
	}
	pages := 0
	for _, d := range stores {
		_, base := copyAt(t, d)
		sto := loadStore(base)
		if sto.Cat == nil {
			continue
		}
		var ids, serials []string
		for _, r := range sto.Cat.Records {
			ids = append(ids, r.ID)
		}
		for _, pg := range sto.Cat.Pages {
			if pg.held != "" {
				ids = append(ids, pg.held)
			}
			for _, it := range pg.items {
				if it.IDStable {
					ids = append(ids, it.ID)
				}
			}
			for _, fv := range pg.FM.fields {
				if fv != nil && fv.Field != nil && fv.Field.Type == "serial" && fv.One != "" {
					serials = append(serials, fv.Field.Name+": "+fv.One)
				}
			}
		}
		ids = spread(ids, sampled(12, 6))
		for _, pg := range sto.Cat.Pages {
			pages++
			b, err := base.bytes(pg.Path)
			if err != nil {
				t.Fatal(err)
			}
			text := string(b)
			tries := map[string]string{
				"unchanged":  text,
				"a line":     strings.TrimRight(text, "\n") + "\n\nOne more line.\n",
				"no id":      withoutKey(text, "id"),
				"no parent":  withoutKey(text, "parent"),
				"no blocked": withoutKey(text, "blocked_by"),
			}
			for i, id := range ids {
				tries[fmt.Sprintf("id %d", i)] = withKey(withoutKey(text, "id"), "id: "+id)
				tries[fmt.Sprintf("blocked_by %d", i)] = withKey(withoutKey(text, "blocked_by"), "blocked_by: "+id)
				tries[fmt.Sprintf("parent %d", i)] = withKey(withoutKey(text, "parent"), "parent: "+id)
			}
			for i, sv := range serials {
				name, _, _ := strings.Cut(sv, ":")
				tries[fmt.Sprintf("serial %d", i)] = withKey(withoutKey(text, name), sv)
			}
			var names []string
			for n := range tries {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				want := pageSummary(wholePage(base, pg.Path, tries[n]))
				if got := pageSummary(sto.pageAlone(base, pg.Path, tries[n])); got != want {
					t.Errorf("%s, %s (%s):\nalone: %s\nwhole: %s", d, pg.Path, n, got, want)
				}
			}
			// The page copied to a path before and after its own.
			folder := filepath.ToSlash(filepath.Dir(pg.Path))
			for _, p := range []string{folder + "/0000 copy.md", folder + "/zzzz copy.md", pg.Path[:len(pg.Path)-3] + " copy.md"} {
				want := pageSummary(wholePage(base, p, text))
				if got := pageSummary(sto.pageAlone(base, p, text)); got != want {
					t.Errorf("%s, %s copied to %s:\nalone: %s\nwhole: %s", d, pg.Path, p, got, want)
				}
			}
		}
	}
	if pages < sampled(100, 30) {
		t.Fatalf("only %d pages read", pages)
	}
	t.Logf("%d stores, %d pages", len(stores), pages)
}

// A page of the store folder's own files is parsed against the whole store:
// such a source, whose type cannot be a map key, is never one a write read
// over some files, and asking for it does not stop the program.
func TestParsedPageOfTheStoreFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "topictree.yaml"), []byte("format: 3\npaths:\n  'pages/': {kind: page}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	_ = parsedPage(diskSource{held: map[string]bool{}}, "pages/a.md", "# A\n")
}
