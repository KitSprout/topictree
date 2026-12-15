package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Store is a store as read through a source: its settings, its list files,
// its records, and every problem check lists.
type Store struct {
	Root     string
	Settings *Settings
	Lists    *Lists
	Cat      *Catalog
	Problems []Problem // in printing order: topictree.yaml, then the other files by path
	from     source    // what it was read through
}

// The kinds the refusal patterns report that are personal data; every other
// kind is a secret. refuse.secrets and refuse.personal_data turn each off.
var personalKinds = []string{"e-mail address", "mobile number", "international phone number", "landline number",
	"phone number", "national ID number", "street address"}

// passes lists the kinds a store's settings let through. While the settings
// cannot be read, nothing is let through: which kinds the store turned on is
// not known.
func passes(s *Settings) map[string]bool {
	a := map[string]bool{}
	if s.Broken || s.Missing || s.NotPlain != "" {
		return a
	}
	for k := range refusalKinds {
		personal := contains(personalKinds, k)
		if (personal && !s.Refuse["personal_data"]) || (!personal && !s.Refuse["secrets"]) {
			a[k] = true
		}
	}
	for _, k := range s.RefuseAllow {
		a[k] = true // refuse.allow
	}
	for _, k := range s.RefuseOn {
		delete(a, k) // turned on, or overridden, by refuse.add
	}
	return a
}

// with adds kinds to a set of kinds that pass.
func with(a map[string]bool, kinds ...string) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for _, k := range kinds {
		out[k] = true
	}
	return out
}

// loadStore reads a store through a source. A snapshot git holds (a
// commit's tree, the index), with files laid over it or not, is read once in a
// process: one command reads the same tree for several of its steps, and a
// store as read is not changed afterwards.
func loadStore(from source) *Store {
	k := sourceKey(from)
	if k == "" {
		return readStore(from)
	}
	k = st.copy + "\x00" + k
	for i, m := range storesRead {
		if m.key == k {
			copy(storesRead[1:i+1], storesRead[:i])
			storesRead[0] = m
			return m.sto
		}
	}
	sto := readStore(from)
	if len(storesRead) < keptStores {
		storesRead = append(storesRead, storeRead{})
	}
	copy(storesRead[1:], storesRead)
	storesRead[0] = storeRead{k, sto}
	return sto
}

// storesRead are the stores this process read from git's snapshots, the
// latest used first; a push's check reads each commit's tree after the one
// before it, so a few are enough.
var storesRead []storeRead

const keptStores = 4

type storeRead struct {
	key string
	sto *Store
}

// sourceKey names what a source holds, "" when it cannot say: the working
// folder changes while a command runs.
func sourceKey(from source) string {
	switch s := from.(type) {
	case *gitSource:
		if s.key == "" {
			paths := make([]string, 0, len(s.files))
			for p := range s.files {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			h := sha256.New()
			for _, p := range paths {
				fmt.Fprintf(h, "%s\x00%s\x00%s\n", p, s.files[p].mode, s.files[p].sha)
			}
			s.key = "git " + hex.EncodeToString(h.Sum(nil))
		}
		return s.key
	case *overSource:
		base := sourceKey(s.base)
		if base == "" {
			return ""
		}
		var paths []string
		for p := range s.put {
			paths = append(paths, p)
		}
		for p := range s.gone {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%v\n", base, s.onDisk)
		for _, p := range paths {
			if b, put := s.put[p]; put {
				fmt.Fprintf(h, "put %s\x00%x\n", p, sha256.Sum256(b))
			} else {
				fmt.Fprintf(h, "gone %s\n", p)
			}
		}
		return "over " + hex.EncodeToString(h.Sum(nil))
	}
	return ""
}

// readStore reads a store through a source.
func readStore(from source) *Store {
	prev := src
	src = from
	defer func() { src = prev }()
	unnormal = map[string][]string{}
	sto := &Store{Root: st.copy, from: from}
	s := loadSettings()
	sto.Settings = s
	sto.Problems = append(sto.Problems, s.Problems...)
	if s.Missing || s.NotPlain != "" || s.NewerFormat != "" || s.NotFormat3 {
		return sto // nothing else can be read by settings that are not there
	}
	var ps []Problem
	sto.Lists, ps = loadLists(s)
	sto.Problems = append(sto.Problems, ps...)
	sto.Cat = loadCatalog(s, sto.Lists)
	sto.Cat.from = from
	sto.Problems = append(sto.Problems, sto.Cat.Problems...)
	sto.Problems = append(sto.Problems, sto.fileProblems()...)
	sto.Problems = append(sto.Problems, unreadFolders3(s)...)
	sortProblems(sto.Problems)
	// a record's problem says how it is repaired where the records are
	for i := range sto.Problems {
		sto.Problems[i].recDir, sto.Problems[i].recSet = s.Records, true
	}
	return sto
}

// fileProblems finds what the rules for TopicTree's own files say of the files
// that were read, and of the topic pages: a git conflict marker, a line that
// looks like a key, a password or personal data, a page that is no page, and
// the files that need normalizing.
func (sto *Store) fileProblems() []Problem {
	s := sto.Settings
	var ps []Problem
	pass := passes(s)
	defer scans.flush()
	// One line names the file; the others show once it is repaired.
	report := func(path, text string, line int, kind string) {
		if n := conflictMarker(text); n > 0 {
			ps = append(ps, newProblem(path, n, "rule-conflict"))
		}
		if kind != "" {
			ps = append(ps, newProblem(path, line, "rule-leak", fixed(aKind(kind))))
		}
	}
	// scan gives a file's first line that looks like a key, a password or
	// personal data: outside passes everywhere but in a decision's Words, where
	// inside passes. Each text is scanned once (scancache.go).
	scan := func(path, text string, outside, inside map[string]bool) {
		r := scans.leak(text, outside, inside)
		report(path, text, r.line, r.kind)
	}
	if text, missing, notPlain := readPlain(settingsFile); !missing && notPlain == "" {
		// The e-mail pattern does not apply to owners and author.email; these
		// kinds vary by line, so this one file is scanned on every call.
		line, kind := 0, ""
		for i, l := range strings.Split(text, "\n") {
			a := pass
			// A file that cannot be read as YAML does not say which lines those are.
			if s.MailLines[i+1] || s.Broken {
				a = with(pass, "e-mail address")
			}
			// refuse.add's own entries are not checked by its patterns.
			if s.RefuseLines[i+1] {
				a = with(a, patternLabels(s.RefuseAdd)...)
			}
			if k := lineKind(l, a); k != "" {
				line, kind = i+1, k
				break
			}
		}
		report(settingsFile, text, line, kind)
	}
	if sto.Lists != nil {
		seen := map[string]bool{}
		files := []*ListFile{sto.Lists.Tree, sto.Lists.Owner}
		for _, lf := range sto.Lists.Fields {
			files = append(files, lf)
		}
		for _, lf := range files {
			if lf == nil || lf.Missing || lf.NotRead != "" || seen[lf.Path] {
				continue
			}
			seen[lf.Path] = true
			if text, missing, notPlain := readPlain(lf.Path); !missing && notPlain == "" {
				scan(lf.Path, text, pass, pass)
			}
		}
	}
	if sto.Cat != nil {
		for _, r := range sto.Cat.All {
			if kind, size := src.stat(r.Path); kind != "file" || size > maxRecordSize {
				continue
			}
			text, missing, notPlain := readPlain(r.Path)
			if missing || notPlain != "" {
				continue
			}
			// A decision's allow: names the kinds the user saw in its Words and
			// said yes to; they pass there and nowhere else.
			inside := pass
			if r.Kind == "decision" {
				inside = with(pass, r.lists["allow"]...)
			}
			scan(r.Path, text, pass, inside)
		}
	}
	// The pages of declared kinds, and the text files in the paths a store
	// declares in paths, where they are read.
	var under []string
	for _, f := range []string{s.Records, s.Pages, s.Lists} {
		if f != "" {
			under = append(under, strings.TrimSuffix(f, "/"))
		}
	}
	under = append(under, settingsFile)
	if sto.Cat != nil {
		scanned := map[string]bool{}
		for _, pg := range sto.Cat.Pages {
			scanned[pg.Path] = true
			under = append(under, pg.Path)
			scan(pg.Path, strings.Join(pg.Lines, "\n"), pass, pass)
		}
		for _, r := range s.Paths {
			// an entry under an excluded folder that sets no kind is not read
			if !r.Closed && r.Kind != "excluded" && !s.Unread(r.Path) {
				under = append(under, strings.TrimSuffix(r.Path, "/"))
			}
		}
		var declared []string
		for _, p := range src.allFiles() {
			if !scanned[p] && !s.Unread(p) && !hiddenPath(p) && ((!fixedPath(p, s) && declaredPath(p, s)) || ownPlain3(p, s) || nestedList3(p, s)) {
				declared = append(declared, p)
			}
		}
		prefetchAll(src, declared)
		for _, p := range declared {
			if why := plainIn(p); why != "" {
				if (ownPlain3(p, s) || nestedList3(p, s)) && !inFolder(p, s.Records) && nested3(p, s) {
					// format 3: a link or another file that is not plain in a
					// subfolder of the pages or lists folder shows; the
					// records walk tells its own
					ps = append(ps, newProblem(p, 1, "rule-plain", fixed(why)))
				}
				continue
			}
			if kind, size := src.stat(p); kind != "file" || size > maxPageSize {
				continue
			}
			if b, err := src.bytes(p); err == nil && textFile(b) {
				scan(p, normalizeText(b), pass, pass)
			}
		}
	}
	if kind, _ := src.stat(strings.TrimSuffix(s.Pages, "/")); s.Pages != "" && kind == "dir" {
		ents, _ := src.entries(strings.TrimSuffix(s.Pages, "/"))
		var pages []string
		for _, e := range ents {
			p := s.Pages + e.name
			switch slug, isPage := strings.CutSuffix(e.name, ".md"); {
			case strings.HasPrefix(e.name, "."):
			case e.kind == "dir" && !holdsMarkdown(p):
				// format 3: a folder of the store's own files (no page in it)
			case e.kind == "dir":
				ps = append(ps, newProblem(p, 1, "page-folder", fixed(s.Pages)))
			case e.kind != "file":
				ps = append(ps, newProblem(p, 1, "rule-plain", fixed(plainIn(p))))
			case !isPage:
				// format 3: only .md files are a kind's files; another file in the
				// pages folder is the store's own
			case !isPage || !slugOK(slug):
				ps = append(ps, newProblem(p, 1, "page-name", fixed(s.Pages)))
			default:
				pages = append(pages, p)
			}
		}
		prefetchAll(src, pages)
		for _, p := range pages {
			text, missing, notPlain := readPlain(p)
			if missing || notPlain != "" {
				continue
			}
			if first, _, _ := strings.Cut(text, "\n"); !strings.HasPrefix(first, "# ") || strings.TrimSpace(first[2:]) == "" {
				ps = append(ps, newProblem(p, 1, "page-title"))
			}
			scan(p, text, pass, pass)
		}
	}
	for path, needs := range unnormal {
		ps = append(ps, newProblem(path, 1, "normalize", fixed(strings.Join(needs, ", "))))
	}
	// An executable file or a submodule on TopicTree's paths, which git holds
	// with its mode and a folder on disk may not show: one that arrived with an
	// ALERT still needs repair.
	said := map[string]bool{}
	for _, p := range ps {
		if p.Code == "rule-plain" {
			said[p.Path] = true
		}
	}
	for _, m := range oddModes(src, under) {
		if !said[m.path] {
			what := "an executable file"
			if m.mode == "160000" {
				what = "a submodule"
			}
			ps = append(ps, newProblem(m.path, 1, "rule-plain", fixed(m.path+" is "+what+"; only plain files belong in TopicTree")))
		}
	}
	return ps
}

// countOf writes a count with its word: "1 problem", "2 problems".
func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// counts gives how many problems there are, in how many files, and how many
// of them stop writing commands.
func counts(ps []Problem) (n, files, stops int) {
	seen := map[string]bool{}
	for _, p := range ps {
		n++
		if p.Path != "" && !seen[p.Path] {
			seen[p.Path] = true
			files++
		}
		if p.Stops {
			stops++
		}
	}
	return n, files, stops
}

// stopLine says that the settings' problems stop writing commands.
func stopLine(stops int) string {
	switch {
	case stops == 1:
		return settingsFile + " has 1 problem that stops writing commands until it is fixed."
	case stops > 1:
		return fmt.Sprintf("%s has %d problems that stop writing commands until they are fixed.", settingsFile, stops)
	}
	return ""
}

// problemLines is what a reading command says of the store's problems: one
// line with their count, and the line about writing commands.
func (sto *Store) problemLines(w io.Writer) {
	n, files, stops := counts(sto.Problems)
	if n > 0 {
		fmt.Fprintf(w, "%s in %s; %s lists them.\n", countOf(n, "format problem"), countOf(files, "file"), storeCmds("topictree check"))
	}
	if l := stopLine(stops); l != "" {
		fmt.Fprintln(w, l)
	}
}

// unusable says why the store's settings cannot be used at all; "" when they can.
func (sto *Store) unusable() string {
	return unusableSettings(sto.Settings, sto.Root)
}

func unusableSettings(s *Settings, root string) string {
	switch {
	case s.NotPlain != "":
		return s.NotPlain + ". It is not read."
	case s.Missing:
		return fmt.Sprintf("no %s at the top of %s. Every store needs one, with owners.", settingsFile, root)
	case s.NewerFormat != "":
		return fmt.Sprintf("the data is in format %s, newer than this topictree understands (%d); update topictree.", s.NewerFormat, newestFormat)
	case s.NotFormat3:
		return notFormat3Text
	case s.NoOwners:
		return settingsFile + " names no owners. Fix: add owners: with the e-mail commit identities of the people who commit to this store by hand."
	}
	return ""
}

// mustRead stops a reading command when the store cannot be read.
func (sto *Store) mustRead() {
	if why := sto.unusable(); why != "" {
		if sto.Settings.NewerFormat != "" {
			die("%s Nothing written.", why)
		}
		die("%s Nothing shown.", why)
	}
}

// mustWrite stops a writing command when the store cannot be written to: its
// settings cannot be used, or have a problem that stops writing commands.
func (sto *Store) mustWrite() {
	if why := sto.unusable(); why != "" {
		die("%s Nothing written.", why)
	}
	if _, _, stops := counts(sto.Problems); stops > 0 {
		what := "them"
		if stops == 1 {
			what = "it"
		}
		die("%s; topictree check lists %s. Nothing written.", strings.TrimSuffix(stopLine(stops), "."), what)
	}
}

// openRead is how a reading command opens: the store folder, the latest from the
// remote when the last fetch is old, the store, and the line about its
// problems.
func openRead() *Store {
	st.setup()
	st.refreshIfStale()
	sto := loadStore(workSource())
	sto.mustRead()
	sto.problemLines(std.err)
	return sto
}
