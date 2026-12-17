package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func TestGitBlobPrefetchBatchesUniqueIDs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell wrapper for Git")
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"copy.md": "blob 0\n"}
	var paths []string
	for i := range 1001 {
		p := fmt.Sprintf("blob-%04d.md", i)
		paths = append(paths, p)
		files[p] = fmt.Sprintf("blob %d\n", i)
	}
	paths = append(paths, "copy.md")
	dir := storeIn(t, files)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", ".")
	g, err := indexSource()
	if err != nil {
		t.Fatal(err)
	}
	previous := blobsRead
	blobsRead = map[string][]byte{}
	t.Cleanup(func() { blobsRead = previous })

	wrapper := t.TempDir()
	requests := filepath.Join(wrapper, "requests")
	const script = `#!/bin/sh
set -eu
# git is called with -c core.fsmonitor=false first
if [ "$3" = cat-file ] && [ "$4" = --batch ]; then
	printf 'batch\n' >>"$TT_TEST_BATCH_REQUESTS"
	tee -a "$TT_TEST_BATCH_REQUESTS" | "$TT_TEST_REAL_GIT" "$@"
else
	exec "$TT_TEST_REAL_GIT" "$@"
fi
`
	if err := os.WriteFile(filepath.Join(wrapper, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TT_TEST_REAL_GIT", gitPath)
	t.Setenv("TT_TEST_BATCH_REQUESTS", requests)
	t.Setenv("PATH", wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))

	g.prefetch(paths)
	for p, want := range files {
		if b := g.files[p]; !b.read || string(b.data) != want {
			t.Errorf("prefetched %s = %q, read = %t, want %q", p, b.data, b.read, want)
		}
	}
	b, err := os.ReadFile(requests)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []int
	var blobIDs []string
	for _, batch := range strings.Split(strings.TrimPrefix(string(b), "batch\n"), "batch\n") {
		ids := strings.Fields(batch)
		sizes = append(sizes, len(ids))
		blobIDs = append(blobIDs, ids...)
	}
	if !reflect.DeepEqual(sizes, []int{1000, 1}) {
		t.Errorf("batch sizes = %v, want [1000 1]", sizes)
	}
	duplicate := g.files["copy.md"].sha
	if got := strings.Count(strings.Join(blobIDs, "\n"), duplicate); got != 1 {
		t.Errorf("Git received the shared blob ID %d times, want once", got)
	}
}

func checkGitBlobBatch(t *testing.T, files map[string]string, read func(*gitSource)) {
	t.Helper()
	dir := storeIn(t, files)
	gitIn(t, dir, "init", "-q")
	var paths []string
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	shas := strings.Fields(gitIn(t, dir, append([]string{"hash-object", "-w", "--"}, paths...)...))
	if len(shas) != len(paths) {
		t.Fatalf("git returned %d blobs for %d files", len(shas), len(paths))
	}
	g := newGitSource()
	for i, path := range paths {
		g.add(path, "100644", shas[i])
	}
	previousBlobs, previousUnnormal := blobsRead, unnormal
	blobsRead = map[string][]byte{}
	unnormal = map[string][]string{}
	t.Cleanup(func() { blobsRead, unnormal = previousBlobs, previousUnnormal })
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)
	withSource(g, func() { read(g) })
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	const call = "built-in: git cat-file "
	calls, batches := strings.Count(string(b), call), strings.Count(string(b), call+"--batch")
	if calls != 1 || batches != 1 {
		t.Errorf("git cat-file ran %d times (%d batch calls), want one batch call", calls, batches)
	}
}

func TestCustomRecordsPrefetch(t *testing.T) {
	const folder = "log/"
	const ignored = folder + "readme.txt"
	files := map[string]string{ignored: "The store's own file.\n"}
	ids := []string{a1, a2, a3}
	for _, id := range ids {
		path := folder + strings.TrimPrefix(recPath(id), "records/")
		files[path] = recText(id, "note", "topic: storage", "Note "+id)
	}
	checkGitBlobBatch(t, files, func(g *gitSource) {
		s := &Settings{Records: folder}
		ls := &Lists{Tree: &ListFile{Values: []*ListValue{{Name: "storage"}}}}
		cat := loadCatalog(s, ls)
		if len(cat.Records) != len(ids) || len(cat.Problems) != 0 {
			t.Errorf("read %d records, want %d, with no problems: %v", len(cat.Records), len(ids), cat.Problems)
		}
		if g.files[ignored].read {
			t.Errorf("read %s while loading the records", ignored)
		}
	})
}

func TestTopicPagesPrefetch(t *testing.T) {
	const ignored = "topics/.draft.md"
	files := map[string]string{
		"topics/alfa.md":    "# Alfa\n",
		"topics/bravo.md":   "Missing a title.\n",
		"topics/charlie.md": "# Charlie\n",
		ignored:             "A hidden page.\n",
	}
	checkGitBlobBatch(t, files, func(g *gitSource) {
		sto := &Store{Settings: &Settings{Pages: "topics/"}}
		if got := found(sto.fileProblems()); !reflect.DeepEqual(got, []string{"topics/bravo.md:1 page-title"}) {
			t.Errorf("topic page problems = %v, want a missing title on bravo.md", got)
		}
		if g.files[ignored].read {
			t.Errorf("the hidden page %s was read", ignored)
		}
	})
}

// The commits read ahead with one git call hold what reading each commit on
// its own gives: its parents (a root, a commit, a merge), its author's
// e-mail and its whole message.
func TestReadCommitsIsEachRead(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=c", "GIT_COMMITTER_EMAIL=c@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "dev")
	run("commit", "-q", "--allow-empty", "-m", "root")
	run("checkout", "-q", "-b", "side")
	run("commit", "-q", "--allow-empty", "-m", "side\n\nA body\nof two lines.\n\nTrailer: x")
	run("checkout", "-q", "dev")
	run("commit", "-q", "--allow-empty", "-m", "main line")
	run("merge", "-q", "--no-ff", "-m", "merge of side", "side")
	ids := strings.Fields(run("rev-list", "--all"))
	if len(ids) != 4 {
		t.Fatalf("%d commits", len(ids))
	}
	commitsRead = map[string]*commitInfo{}
	t.Cleanup(func() { commitsRead = map[string]*commitInfo{} })
	readCommits(ids)
	for _, c := range ids {
		got := commitsRead[c]
		if got == nil {
			t.Fatalf("%s not read", c)
		}
		msg, _ := git("log", "-1", "--format=%B", c)
		mail, _ := git("log", "-1", "--format=%ae", c)
		pl, _ := git("rev-list", "--parents", "-n", "1", c)
		want := &commitInfo{parents: strings.Fields(pl)[1:], mail: mail, msg: msg}
		if len(want.parents) == 0 {
			want.parents = nil
		}
		if len(got.parents) == 0 {
			got.parents = nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read ahead %+v, each read %+v", c, got, want)
		}
	}
}

// Past the limit, the loose objects are packed; under it, nothing changes.
func TestPackLoose(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	gitIn := func(stdin string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitIn("", "init", "-q")
	for i := 0; i < 10; i++ { // each commit leaves a blob, a tree and the commit loose
		if err := os.WriteFile("f", []byte(strings.Repeat("x", i+1)), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn("", "add", "f")
		gitIn("", "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "-m", "c")
	}
	loose := func() string {
		for _, l := range strings.Split(gitIn("", "count-objects", "-v"), "\n") {
			if v, ok := strings.CutPrefix(l, "count: "); ok {
				return v
			}
		}
		return ""
	}
	keep := looseLimit
	t.Cleanup(func() { looseLimit = keep })
	looseLimit = 40
	packLoose()
	if n := loose(); n != "30" {
		t.Fatalf("under the limit: %s loose objects, want 30", n)
	}
	looseLimit = 20
	packLoose()
	if n := loose(); n != "0" {
		t.Fatalf("past the limit: %s loose objects, want 0", n)
	}
}
