package userconf

import (
	"reflect"
	"strings"
	"testing"
)

func storeByName(f *File, n string) Store {
	s, _ := f.Store(n)
	return s
}

func TestParseOldEveryKind(t *testing.T) {
	text := oldHeader + "\n" +
		"store_dir=/Users/you/topictree/main\n" +
		"store.work=/Users/you/topictree/work\n" +
		"cmd.work=tw\n" +
		"primary=work\n" +
		"gh=/opt/homebrew/bin/gh\n" +
		"gh_config=/Users/you/.config/gh\n" +
		"glab=/bin/glab\nglab_config=/c\nglab_create=yes\n" +
		"commit_name:/Users/you/.claude=alice\n" +
		"foo=bar\n"
	f, old := Parse(text)
	if !old {
		t.Fatal("old = false")
	}
	want := []Store{
		{Name: "main", Folder: "/Users/you/topictree/main", ConfirmCommands: "on"},
		{Name: "work", Folder: "/Users/you/topictree/work", Command: "tw", ConfirmCommands: "on"},
	}
	if got := f.Stores(); !reflect.DeepEqual(got, want) {
		t.Errorf("stores %+v", got)
	}
	if f.Primary() != "work" || f.Get("pr", "gh") != "/opt/homebrew/bin/gh" || f.Get("pr", "glab_create") != "yes" ||
		f.Get("identity", "/Users/you/.claude") != "alice" || f.Get("unknown", "foo") != "bar" {
		t.Errorf("pairs %q", f.Pairs())
	}
	if w := f.Warnings(); len(w) != 1 || !strings.Contains(w[0], "foo") {
		t.Errorf("warnings %q", w)
	}
	if f.NeedsRewrite() {
		t.Error("an old file does not set NeedsRewrite")
	}
}

func TestParseOldStoreDirRepeatsNamed(t *testing.T) {
	f, _ := Parse("store_dir=/p\nstore.work=/p\n")
	if _, ok := f.Store("main"); ok {
		t.Error("main exists")
	}
	if got := f.Stores(); len(got) != 1 || got[0].Name != "work" {
		t.Errorf("stores %+v", got)
	}
	f, _ = Parse("store.work=/p\nstore_dir=/p/\n")
	if _, ok := f.Store("main"); ok {
		t.Error("main exists (store_dir first or last)")
	}
}

func exampleFile() *File {
	f, _ := Parse("")
	f.SetPrimary("work")
	f.PutStore(Store{Name: "work", Folder: "/Users/you/topictree/work", Command: "tw", ConfirmCommands: "on"})
	f.PutStore(Store{Name: "main", Folder: "/Users/you/topictree/main", ConfirmCommands: "on"})
	f.Set("pr", "gh", "/opt/homebrew/bin/gh")
	f.Set("identity", "/Users/you/.claude", "Your Name")
	f.Set("log", "usage", "off")
	return f
}

const exampleText = `primary = work

[store "main"]
folder = /Users/you/topictree/main
confirm_commands = on

[store "work"]
folder = /Users/you/topictree/work
command = tw
confirm_commands = on

[pr]
gh = /opt/homebrew/bin/gh

[identity]
/Users/you/.claude = Your Name

[log]
usage = off
`

func TestRenderLayout(t *testing.T) {
	if got := exampleFile().Render(); got != exampleText {
		t.Errorf("render:\n%s", got)
	}
	if got, _ := Parse(""); got.Render() != "" {
		t.Errorf("empty renders %q", got.Render())
	}
}

func TestRoundTrip(t *testing.T) {
	fixtures := map[string]string{
		"example":     exampleText,
		"old":         oldHeader + "\n# mine\nstore_dir=/a\nstore.x=/b\ncmd.x=tx\nprimary=x\ngh=/g\ncommit_name:/c=n\nzzz=1\njunk\n",
		"comments":    "# top\n\n# above primary\nprimary = x\n\n# above x\n[store \"x\"]\n# above folder\nfolder = /p\n\n[log]\nusage = off\n\n# end\n",
		"unknown":     "[weird]\na = 1\n[store \"Bad\"]\nfolder = /p\n[unknown]\nq = 2\n",
		"names":       "[store \"pr\"]\nfolder = /a\n[store \"log\"]\nfolder = /b\n[pr]\ngh = /g\n[log]\nusage = off\n",
		"oldkeys":     "[log]\nusage = off\nstore.x=/p\ncmd.x=ttx\nprimary=x\ngh=/bin/gh\n",
		"onlycmts":    "# nothing\n# here\n",
		"primaryonly": "# c\nprimary=x",
		"empty":       "",
		// keys under [unknown] are kept verbatim, never read as old-style keys
		"unknownstoredir": "store_dir=/b\nstore.main=/a\n",
		"unknownbadstore": "store.Bad=/p\nfoo=1\n",
		"unknownhandmade": "[store]\nx = /p\n",
		"unknowncmd":      "cmd.x=tx\nstore.y=/y\n",
		"unknownrelative": "commit_name:rel=x\nstore.y=/y\n",
		"stalecmd":        "cmd.=tt\nstore.y=/y\n",
		"emptysections":   "# a\n[log]\n# b\n[store \"x\"]\n# c\n[weird]\n",
	}
	for name, x := range fixtures {
		p, _ := Parse(x)
		q, old := Parse(p.Render())
		if old {
			t.Errorf("%s: rendered text read as old", name)
		}
		if !reflect.DeepEqual(q.Pairs(), p.Pairs()) {
			t.Errorf("%s: pairs differ\n%q\n%q", name, p.Pairs(), q.Pairs())
		}
		if q.Render() != p.Render() {
			t.Errorf("%s: render differs\n%s\n---\n%s", name, p.Render(), q.Render())
		}
		if q.NeedsRewrite() {
			t.Errorf("%s: rendered text needs a rewrite", name)
		}
	}
}

func TestStoreNamesPrAndLog(t *testing.T) {
	f := exampleFile()
	f.PutStore(Store{Name: "pr", Folder: "/a"})
	f.PutStore(Store{Name: "log", Folder: "/b"})
	g, old := Parse(f.Render())
	if old {
		t.Fatal("old")
	}
	if storeByName(g, "pr").Folder != "/a" || storeByName(g, "log").Folder != "/b" {
		t.Errorf("stores %+v", g.Stores())
	}
	if g.Get("pr", "gh") != "/opt/homebrew/bin/gh" || g.Get("log", "usage") != "off" || g.Get("pr", "folder") != "" {
		t.Errorf("pairs %q", g.Pairs())
	}
}

func TestOldKeysInNewFile(t *testing.T) {
	f, old := Parse("[log]\nusage = off\nstore.x=/p\ncmd.x=ttx\nprimary=x\ngh=/bin/gh\n")
	if old {
		t.Fatal("old")
	}
	if s := storeByName(f, "x"); s.Folder != "/p" || s.Command != "ttx" {
		t.Errorf("x %+v", s)
	}
	if f.Primary() != "x" || f.Get("pr", "gh") != "/bin/gh" || f.Get("log", "usage") != "off" {
		t.Errorf("pairs %q", f.Pairs())
	}
	if k := f.Keys("log"); !reflect.DeepEqual(k, []string{"usage"}) {
		t.Errorf("log keys %q", k)
	}
	if !f.NeedsRewrite() {
		t.Error("NeedsRewrite false")
	}
	g, _ := Parse("[store \"x\"]\nfolder = /p\n")
	if g.NeedsRewrite() {
		t.Error("clean file needs a rewrite")
	}
	g, _ = Parse("[store \"x\"]\nfolder = /p\nstore.x=/q\n")
	if s := storeByName(g, "x"); s.Folder != "/q" {
		t.Errorf("override: %+v", s)
	}
	if g.StoreErr("x") != "" {
		t.Errorf("override is not a conflict: %s", g.StoreErr("x"))
	}
}

func TestDuplicates(t *testing.T) {
	f, _ := Parse("[store \"x\"]\nfolder = /a\ncommand = t1\ncommand = t2\n")
	if len(f.Warnings()) != 1 {
		t.Errorf("warnings %q", f.Warnings())
	}
	if storeByName(f, "x").Command != "t2" {
		t.Errorf("command %q", storeByName(f, "x").Command)
	}
	if len(f.Warnings()) == 0 {
		t.Error("no warning")
	}
	f, _ = Parse("[store \"x\"]\nfolder = /a\n[store \"x\"]\nfolder = /b\n")
	if e := f.StoreErr("x"); !strings.Contains(e, "/a") || !strings.Contains(e, "/b") {
		t.Errorf("StoreErr %q", e)
	}
	if f.StoreErr("none") != "" {
		t.Error("missing store refused")
	}
}

func TestCommentsCarried(t *testing.T) {
	f, old := Parse(oldHeader + "\n# mine\nstore.x=/p#q\njunk\n")
	if !old {
		t.Fatal("not old")
	}
	r := f.Render()
	if !strings.HasPrefix(r, "# Carried over from the file before 0.14.0:\n# mine\n# junk\n") {
		t.Errorf("render:\n%s", r)
	}
	if strings.Contains(r, "TopicTree's settings for this user") {
		t.Error("0.13.x header kept")
	}
	if w := f.Warnings(); len(w) != 1 || !strings.Contains(w[0], "junk") {
		t.Errorf("warnings %q", w)
	}
	if storeByName(f, "x").Folder != "/p#q" {
		t.Errorf("folder %q", storeByName(f, "x").Folder)
	}
}

func TestNewFileCommentsKept(t *testing.T) {
	in := "# about x\n[store \"x\"]\n# where\nfolder = /p\n\n[store \"y\"]\nfolder = /q\n\n# last words\n"
	f, _ := Parse(in)
	if got := f.Render(); got != "# about x\n[store \"x\"]\n# where\nfolder = /p\n\n[store \"y\"]\nfolder = /q\n\n# last words\n" {
		t.Errorf("render:\n%s", got)
	}
	if !f.RemoveStore("x") {
		t.Fatal("remove")
	}
	got := f.Render()
	if strings.Contains(got, "about x") || strings.Contains(got, "where") {
		t.Errorf("comments of x stay:\n%s", got)
	}
	if !strings.Contains(got, "# last words") {
		t.Errorf("end comment lost:\n%s", got)
	}
}

func TestConvertOddInput(t *testing.T) {
	const folder = `/a b/c=d#e "f" 東`
	for _, text := range []string{
		"\ufeffstore.w = " + folder + "\r\n",
		"store.w\t=\t" + folder + "\t\r\n",
		"# c\r\nstore.w = " + folder,
	} {
		f, old := Parse(text)
		if !old {
			t.Fatalf("%q not old", text)
		}
		g, old := Parse(f.Render())
		if old || storeByName(g, "w").Folder != folder {
			t.Errorf("%q -> %q", text, storeByName(g, "w").Folder)
		}
	}
}

func TestConfirmLine(t *testing.T) {
	f, _ := Parse("primary = x\n\n[store \"x\"]\nconfirm_commands = maybe\nfolder = /p\n")
	if s := storeByName(f, "x"); s.ConfirmCommands != "maybe" || s.ConfirmLine != 4 {
		t.Errorf("%+v", s)
	}
	f, _ = Parse("[store \"x\"]\nfolder = /p\n")
	if storeByName(f, "x").ConfirmLine != 0 {
		t.Error("line without key")
	}
}

func TestSettersAndRename(t *testing.T) {
	f := exampleFile()
	if !f.RenameStore("work", "job") || f.Primary() != "job" || storeByName(f, "job").Command != "tw" {
		t.Errorf("rename: %q %+v", f.Primary(), f.Stores())
	}
	if f.RenameStore("job", "main") || f.RenameStore("nope", "x") || f.RenameStore("job", "All") {
		t.Error("bad rename accepted")
	}
	if !f.Unset("pr", "gh") || f.Unset("pr", "gh") || f.Get("pr", "gh") != "" {
		t.Error("unset")
	}
	f.SetPrimary("")
	if strings.Contains(f.Render(), "primary") {
		t.Error("primary kept")
	}
	f.PutStore(Store{Name: "main", Folder: "/z"})
	if storeByName(f, "main").Folder != "/z" || len(f.Stores()) != 2 {
		t.Errorf("replace: %+v", f.Stores())
	}
	f.PutStore(Store{Name: "Bad!", Folder: "/z"})
	if len(f.Stores()) != 2 {
		t.Error("bad name put")
	}
}

func TestUnknownHeaders(t *testing.T) {
	f, _ := Parse("[weird]\na = 1\n[store \"Bad\"]\nfolder = /p\n[identity]\nrelative = x\n")
	if f.Get("unknown", `"weird".a`) != "1" || f.Get("unknown", `"store \"Bad\"".folder`) != "/p" || f.Get("unknown", "identity.relative") != "x" {
		t.Errorf("pairs %q", f.Pairs())
	}
	if len(f.Warnings()) != 5 {
		t.Errorf("warnings %q", f.Warnings())
	}
	if len(f.Stores()) != 0 {
		t.Errorf("stores %+v", f.Stores())
	}
}

func TestHeaderlessFormats(t *testing.T) {
	for text, wantOld := range map[string]bool{
		"":                   false,
		"# c\nprimary=x":     false,
		"\n\n":               false,
		"primary=x\nfoo=bar": true,
		"store.x=/p":         true,
		"junk":               true,
		"[log]\nusage = off": false,
	} {
		f, old := Parse(text)
		if old != wantOld {
			t.Errorf("%q: old = %v", text, old)
		}
		if _, old := Parse(f.Render()); old {
			t.Errorf("%q: render reads as old", text)
		}
	}
}

func TestUnknownKeysVerbatim(t *testing.T) {
	// old store_dir that differs from store.main stays in [unknown] and is
	// not read back as main's folder
	f, _ := Parse("store_dir=/b\nstore.main=/a\n")
	g, _ := Parse(f.Render())
	if storeByName(g, "main").Folder != "/a" || g.Get("unknown", "store_dir") != "/b" || g.NeedsRewrite() {
		t.Errorf("render:\n%s", f.Render())
	}
	// 0.13.x keeps the last value of a key: the unknown one must not win
	text, _ := f.RenderOld()
	if stores, _ := registryOf013(strings.Split(text, "\n")); len(stores) == 0 || stores[0].dir != "/a" {
		t.Errorf("0.13.x reads %+v from:\n%s", stores, text)
	}
	f, _ = Parse("[store]\nx = /p\n")
	g, _ = Parse(f.Render())
	if len(g.Stores()) != 0 || g.Get("unknown", `"store".x`) != "/p" {
		t.Errorf("hand-made: %q", g.Pairs())
	}
	f, _ = Parse("store.Bad=/p\n")
	if g, _ := Parse(f.Render()); g.NeedsRewrite() {
		t.Error("NeedsRewrite after re-read")
	}
}

func TestCmdWithoutStore(t *testing.T) {
	for _, c := range []struct{ text, key string }{
		{"cmd.=tt\nstore.y=/y\n", "cmd."},
		{"cmd.x=tx\n", "cmd.x"},
	} {
		f, _ := Parse(c.text)
		for _, s := range f.Stores() {
			if s.Folder == "" {
				t.Errorf("%q: store without folder %+v", c.text, s)
			}
		}
		if f.Get("unknown", c.key) == "" || len(f.Warnings()) != 1 {
			t.Errorf("%q: pairs %q warnings %q", c.text, f.Pairs(), f.Warnings())
		}
	}
	// the command keeps its store when store_dir comes later
	f, _ := Parse("cmd.=tt\nstore_dir=/m\n")
	if s := storeByName(f, "main"); s.Folder != "/m" || s.Command != "tt" {
		t.Errorf("main %+v", s)
	}
}

func TestOldRelativeIdentity(t *testing.T) {
	f, _ := Parse("commit_name:rel=x\ncommit_name:/abs=y\n")
	if f.Get("unknown", "commit_name:rel") != "x" || f.Get("identity", "/abs") != "y" || len(f.Warnings()) != 1 {
		t.Errorf("pairs %q warnings %q", f.Pairs(), f.Warnings())
	}
}

func TestOldStoreKeyBeforeSection(t *testing.T) {
	f, _ := Parse("store.x=/q\n[store \"x\"]\nfolder = /p\n")
	if s := storeByName(f, "x"); s.Folder != "/q" || f.StoreErr("x") != "" {
		t.Errorf("x %+v err %q", s, f.StoreErr("x"))
	}
}

func TestOrphanedComments(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"empty value": {"# one\nprimary =\n# two\n[store \"x\"]\nfolder = /p\n",
			"# one\n# two\n[store \"x\"]\nfolder = /p\n"},
		"empty log": {"[store \"x\"]\nfolder = /p\n\n# about log\n[log]\n",
			"[store \"x\"]\nfolder = /p\n\n# about log\n"},
		"empty store": {"# about x\n[store \"x\"]\n# about y\n[store \"y\"]\nfolder = /q\n",
			"# about x\n# about y\n[store \"y\"]\nfolder = /q\n"},
		"empty unknown": {"[store \"x\"]\nfolder = /p\n# stray\n[weird]\n",
			"# stray\n[store \"x\"]\nfolder = /p\n"},
	} {
		f, _ := Parse(c.in)
		if got := f.Render(); got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, c.want)
		}
	}
}

func TestRollbackAppendsAfterUnknown(t *testing.T) {
	f, _ := Parse("[store \"x\"]\nfolder = /p\n[pr]\ngh = /g\n[unknown]\nq = 2\n")
	text := f.Render() + "store.y=/y\ncmd.y=ty\nprimary=y\n"
	g, old := Parse(text)
	if old {
		t.Fatal("old")
	}
	if s := storeByName(g, "y"); s.Folder != "/y" || s.Command != "ty" {
		t.Errorf("y %+v\n%s", s, text)
	}
	if g.Primary() != "y" || !g.NeedsRewrite() || g.Get("unknown", "q") != "2" || storeByName(g, "x").Folder != "/p" {
		t.Errorf("pairs %q rewrite %v", g.Pairs(), g.NeedsRewrite())
	}
}

func TestFolderlessWarningNamesRightKey(t *testing.T) {
	f, _ := Parse("cmd.x=tx\n")
	if w := f.Warnings(); len(w) != 1 || !strings.Contains(w[0], "no store.x") {
		t.Errorf("%q", w)
	}
	f, _ = Parse("cmd.=tt\n")
	if w := f.Warnings(); len(w) != 1 || !strings.Contains(w[0], "no store_dir") {
		t.Errorf("%q", w)
	}
}

// Keys of two unknown headers stay apart in [unknown], through a write too:
// [x] y.z and [x.y] z are two keys.
func TestUnknownHeadersStayApart(t *testing.T) {
	f, _ := Parse("[x]\ny.z = 1\n[x.y]\nz = 2\n")
	for _, w := range f.Warnings() {
		if strings.Contains(w, "twice") {
			t.Errorf("warning %q", w)
		}
	}
	g, _ := Parse(f.Render())
	if d := firstDiff(f.Pairs(), g.Pairs()); d != "" {
		t.Errorf("render lost %s:\n%s", d, f.Render())
	}
	if n := len(g.Keys("unknown")); n != 2 {
		t.Errorf("[unknown] holds %d keys after a write:\n%s", n, f.Render())
	}
}

func TestPutStoreFreshDropsInnerComments(t *testing.T) {
	f, _ := Parse("# above header\n[store \"work\"]\n# f\nfolder = /x\n# c\ncommand = ttw\n# off for now\nconfirm_commands = off\n\n# pr\n[pr]\ngh = gh\n")
	f.PutStoreFresh(Store{Name: "work", Folder: "/x", Command: "ttw", ConfirmCommands: "on"})
	got := f.Render()
	for _, gone := range []string{"# f\n", "# c\n", "off for now"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q kept:\n%s", gone, got)
		}
	}
	for _, kept := range []string{"# above header\n[store", "# pr\n[pr]", "confirm_commands = on"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q lost:\n%s", kept, got)
		}
	}
}

func TestFolderKey(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       map[string]string
	}{
		{"store_dir", "store_dir=/a\n", map[string]string{"main": "store_dir"}},
		{"store.x", "store.x=/a\n", map[string]string{"x": "store.x"}},
		{"store.main", "store.main=/a\n", map[string]string{"main": "store.main"}},
		{"both", "store_dir=/a\nstore.x=/b\n", map[string]string{"main": "store_dir", "x": "store.x"}},
		{"section", "[store \"main\"]\nfolder = /a\n", map[string]string{"main": ""}},
		{"section and store_dir elsewhere", "[store \"main\"]\nfolder = /a\n\nstore_dir=/b\n", map[string]string{"main": "store_dir"}},
		{"section and store_dir the same", "[store \"main\"]\nfolder = /a\n\nstore_dir=/a\n", map[string]string{"main": ""}},
		{"section and store.x", "[store \"x\"]\nfolder = /a\n\nstore.x=/b\n", map[string]string{"x": "store.x"}},
		{"old store.main and store_dir elsewhere", "store.main=/a\nstore_dir=/b\n", map[string]string{"main": "store.main"}},
		{"store_dir as another store's folder", "store.x=/a\nstore_dir=/a\n", map[string]string{"x": "store.x"}},
	} {
		f, _ := Parse(tc.text)
		for n, want := range tc.want {
			if got := f.FolderKey(n); got != want {
				t.Errorf("%s: FolderKey(%q) = %q, want %q", tc.name, n, got, want)
			}
		}
	}
	f, _ := Parse("store_dir=/a\n")
	if f.FolderKey("nope") != "" {
		t.Error("an unknown store has no key")
	}
	f.PutStore(Store{Name: "main", Folder: "/b"})
	if f.FolderKey("main") != "" {
		t.Error("PutStore writes a section: no old key")
	}
	g, _ := Parse("store.x=/a\n")
	g.RenameStore("x", "y")
	if g.FolderKey("y") != "store.x" {
		t.Errorf("a rename keeps the key: %q", g.FolderKey("y"))
	}
}
