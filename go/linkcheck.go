package main

// The internal link check: a write or a
// check-in reads the internal links of the Markdown files it writes and
// judges each by whether a file answers it in the store as the change leaves
// it. A link the change newly breaks refuses the write; one broken before is
// warned about. A delete or a rename also finds the links elsewhere that
// pointed to the file it takes away. External links (anything with a scheme)
// and #anchor parts are never checked. topictree check --full reads every
// file's links (fullLinks).

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	reWikiIn   = regexp.MustCompile(`!?\[\[([^\[\]]+?)\]\]`)
	reMdLinkIn = regexp.MustCompile(`!?\[[^\[\]]*\]\(\s*(<[^<>]*>|[^()\s]+)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	reScheme   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

// pageLink is one internal link of a file.
type pageLink struct {
	line   int    // from 1
	raw    string // as written
	target string // what is looked for: a wikilink's name, a Markdown link's path, decoded
	wiki   bool
}

// linksIn lists a file's internal links, outside fenced code and code spans.
func linksIn(text string) []pageLink {
	var out []pageLink
	fence := ""
	for i, l := range strings.Split(text, "\n") {
		t := strings.TrimLeft(l, " \t")
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		masked := maskLinkSyntax(l)
		for _, m := range reWikiIn.FindAllStringSubmatchIndex(masked, -1) {
			start, end := m[2], m[3]
			if k := strings.IndexAny(masked[start:end], "|#"); k >= 0 {
				end = start + k
			}
			name := strings.TrimSpace(unescapeLink(l[start:end]))
			if name == "" {
				continue // [[#heading]]: a place in the same file
			}
			out = append(out, pageLink{i + 1, l[m[0]:m[1]], name, true})
		}
		for _, m := range reMdLinkIn.FindAllStringSubmatchIndex(masked, -1) {
			start, end := m[2], m[3]
			if masked[start] == '<' && masked[end-1] == '>' {
				start++
				end--
			}
			p := unescapeLink(l[start:end])
			if reScheme.MatchString(p) || strings.HasPrefix(p, "//") {
				continue // external
			}
			if k := strings.IndexAny(p, "#?"); k >= 0 {
				p = p[:k]
			}
			if p == "" {
				continue
			}
			if d, err := url.PathUnescape(p); err == nil {
				p = d
			}
			out = append(out, pageLink{i + 1, l[m[0]:m[1]], p, false})
		}
	}
	return out
}

// maskLinkSyntax hides code spans and escaped delimiters without moving the
// byte offsets of the original link text.
func maskLinkSyntax(l string) string {
	b := []byte(l)
	for i := 0; i < len(l); i++ {
		switch {
		case linkEscape(l, i):
			b[i], b[i+1] = '_', '_'
			i++
		case l[i] == '`':
			start := i
			for i+1 < len(l) && l[i+1] == '`' {
				i++
			}
			for end := i + 1; end < len(l); {
				j := strings.IndexByte(l[end:], '`')
				if j < 0 {
					break
				}
				j += end
				end = j + 1
				for end < len(l) && l[end] == '`' {
					end++
				}
				// Backslashes inside code are literal. Only a run of the
				// same length as the opener ends the span.
				if end-j == i-start+1 {
					for k := start; k < end; k++ {
						b[k] = ' '
					}
					i = end - 1
					break
				}
			}
		}
	}
	return string(b)
}

func linkEscape(s string, i int) bool {
	// Other backslashes can be literal parts of a store path.
	return s[i] == '\\' && i+1 < len(s) && strings.ContainsRune("\\[]()<>`", rune(s[i+1]))
}

func unescapeLink(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if linkEscape(s, i) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// linkFiles is the set of files a link may answer to.
type linkFiles struct {
	exact map[string]bool
	lower map[string][]string // a lower-cased path: the paths
	base  map[string][]string // a lower-cased file name: the paths
	gone  map[string]bool     // taken away by the change: never read from the disk
	disk  bool                // the store folder's files on disk are added
	walk  bool                // they have been
}

func newLinkFiles(paths []string, gone map[string]bool, disk bool) *linkFiles {
	lf := &linkFiles{exact: map[string]bool{}, lower: map[string][]string{}, base: map[string][]string{}, gone: gone, disk: disk}
	for _, p := range paths {
		lf.add(p)
	}
	return lf
}

func (lf *linkFiles) add(p string) {
	if lf.exact[p] {
		return
	}
	lf.exact[p] = true
	lp := strings.ToLower(p)
	lf.lower[lp] = append(lf.lower[lp], p)
	b := path.Base(lp)
	lf.base[b] = append(lf.base[b], p)
}

// fromDisk adds the files present in the store folder that git does not
// hold: a file not checked in counts as present for now.
func (lf *linkFiles) fromDisk() {
	if !lf.disk || lf.walk {
		return
	}
	lf.walk = true
	_ = filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != "." && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if rel := filepath.ToSlash(p); d.Type().IsRegular() && !lf.gone[rel] {
			lf.add(rel)
		}
		return nil
	})
}

// resolve gives the files a link of the file at pg answers to (none: broken;
// two or more: ambiguous), the file whose name differs from the link's only
// in case, and whether the link leaves the store (it is not checked then).
func (lf *linkFiles) resolve(pg string, l pageLink) (hits []string, caseOf string, outside bool) {
	hits, caseOf, outside = lf.look(pg, l)
	if len(hits) == 0 && !outside && lf.disk && !lf.walk {
		lf.fromDisk()
		hits, caseOf, outside = lf.look(pg, l)
	}
	return
}

func (lf *linkFiles) look(pg string, l pageLink) (hits []string, caseOf string, outside bool) {
	if !l.wiki {
		var p string
		if strings.HasPrefix(l.target, "/") {
			p = path.Clean(strings.TrimLeft(l.target, "/"))
		} else {
			p = path.Join(path.Dir(pg), l.target)
		}
		if p == ".." || strings.HasPrefix(p, "../") {
			return nil, "", true
		}
		for _, c := range []string{p, p + ".md"} {
			if lf.exact[c] {
				return []string{c}, "", false
			}
		}
		for f := range lf.exact { // a folder that holds files
			if strings.HasPrefix(f, p+"/") {
				return []string{p}, "", false
			}
		}
		for _, c := range []string{p, p + ".md"} {
			if same := lf.lower[strings.ToLower(c)]; len(same) > 0 {
				return nil, same[0], false
			}
		}
		return nil, "", false
	}
	// A wikilink: by file name across the store, or by a path from its root,
	// without regard to case, as Obsidian resolves it.
	name := strings.TrimLeft(l.target, "/")
	seen := map[string]bool{}
	for _, c := range []string{name, name + ".md"} {
		lc := strings.ToLower(c)
		var found []string
		if strings.Contains(lc, "/") {
			for lp, ps := range lf.lower {
				if lp == lc || strings.HasSuffix(lp, "/"+lc) {
					found = append(found, ps...)
				}
			}
		} else {
			found = lf.base[lc]
		}
		for _, f := range found {
			if !seen[f] {
				seen[f] = true
				hits = append(hits, f)
				if !strings.HasSuffix(f, c) {
					caseOf = f
				}
			}
		}
	}
	sort.Strings(hits)
	if len(hits) != 1 {
		caseOf = ""
	}
	return hits, caseOf, false
}

// unchangeable says whether a file is one no one changes in place: a record,
// or a file of an add-only folder. A link there that a delete or a rename
// breaks is warned about, not refused.
func unchangeable(p string, s *Settings) bool {
	if s == nil {
		return false
	}
	if s.inRecords(p) {
		return true
	}
	m, _ := s.mode3(p)
	return m == "add-only"
}

// linkCheck runs the check on a change built on base, before its gate: it
// refuses a change that newly breaks a link and returns the warnings.
func linkCheck(base source, ops []fileOp, s *Settings) []string {
	gone := map[string]bool{}
	put := map[string][]byte{}
	type written struct {
		path, from string // where the file is, and where it was (a rename)
		old, new   []byte
	}
	var files []written
	movedTo := map[string]string{}
	for _, o := range ops {
		switch o.op {
		case "delete":
			gone[o.path] = true
		case "rename", "move":
			gone[o.path] = true
			b := o.new
			if b == nil {
				b = o.old
			}
			put[o.to] = b
			movedTo[o.path] = o.to
			files = append(files, written{o.to, o.path, o.old, b})
		default:
			put[o.path] = o.new
			files = append(files, written{o.path, o.path, o.old, o.new})
		}
	}
	beforeList := base.allFiles()
	var afterList []string
	for _, p := range beforeList {
		if !gone[p] {
			if _, ok := put[p]; !ok {
				afterList = append(afterList, p)
			}
		}
	}
	for p := range put {
		afterList = append(afterList, p)
	}
	sort.Strings(afterList)
	before := newLinkFiles(beforeList, gone, true)
	after := newLinkFiles(afterList, gone, true)
	var refuse, warn []string
	writtenAt := map[string]bool{}
	for _, f := range files {
		writtenAt[f.path] = true
		if !strings.HasSuffix(f.path, ".md") || !textFile(f.new) {
			continue
		}
		wasBroken := map[string]bool{}
		if f.old != nil {
			for _, l := range linksIn(string(f.old)) {
				if hits, _, out := before.resolve(f.from, l); len(hits) == 0 && !out {
					wasBroken[l.raw] = true
				}
			}
		}
		for _, l := range linksIn(string(f.new)) {
			hits, caseOf, out := after.resolve(f.path, l)
			switch {
			case out:
			case len(hits) == 0:
				msg := fmt.Sprintf("%s line %d: %s points to no file in the store", f.path, l.line, l.raw)
				if caseOf != "" {
					msg += fmt.Sprintf(" (%s differs only in case)", caseOf)
				}
				if wasBroken[l.raw] {
					warn = append(warn, msg+"; it was broken before this change")
				} else {
					refuse = append(refuse, msg)
				}
			case len(hits) > 1:
				warn = append(warn, fmt.Sprintf("%s line %d: %s is answered by %d files (%s); name the one meant by its path", f.path, l.line, l.raw, len(hits), strings.Join(hits, ", ")))
			case caseOf != "":
				warn = append(warn, fmt.Sprintf("%s line %d: %s differs in case from %s, which a site built from the store may not find", f.path, l.line, l.raw, caseOf))
			}
		}
	}
	// The links elsewhere: to a file the change takes away, or to a name a new
	// file makes ambiguous.
	newName := false
	for p := range put {
		if !contains(beforeList, p) && len(before.base[path.Base(strings.ToLower(p))]) > 0 {
			newName = true
		}
	}
	if len(gone) > 0 || newName {
		for _, p := range afterList {
			if writtenAt[p] || !strings.HasSuffix(p, ".md") {
				continue
			}
			b, err := base.bytes(p)
			if err != nil || !textFile(b) {
				continue
			}
			for _, l := range linksIn(string(b)) {
				was, _, out := before.resolve(p, l)
				if out || len(was) == 0 {
					continue
				}
				is, _, _ := after.resolve(p, l)
				switch {
				case len(is) == 0:
					what := "removes"
					if to := movedTo[was[0]]; to != "" {
						what = "moves to " + to
					}
					msg := fmt.Sprintf("%s line %d: %s pointed to %s, which this change %s", p, l.line, l.raw, was[0], what)
					if unchangeable(p, s) {
						warn = append(warn, msg+"; that file is not changed in place, so its link stays broken")
					} else {
						refuse = append(refuse, msg)
					}
				case len(is) > 1 && len(was) == 1:
					warn = append(warn, fmt.Sprintf("%s line %d: %s is answered by %d files after this change (%s); name the one meant by its path", p, l.line, l.raw, len(is), strings.Join(is, ", ")))
				}
			}
		}
	}
	if len(refuse) > 0 {
		die("the change would break internal links:\n  %s\nCorrect the links, in the same check-in for the files that link to a renamed or removed one, or keep the file. Nothing written.", strings.Join(refuse, "\n  "))
	}
	return warn
}

// fullLinks is topictree check --full's reading of every file's links in the
// store folder as it stands: the broken ones, the ambiguous wikilinks and the
// case differences.
func fullLinks() []string {
	src := workSource()
	files := src.allFiles()
	lf := newLinkFiles(files, map[string]bool{}, true)
	var out []string
	for _, p := range files {
		if !strings.HasSuffix(p, ".md") || hiddenPath(p) {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil || !textFile(b) {
			continue
		}
		for _, l := range linksIn(string(b)) {
			hits, caseOf, out2 := lf.resolve(p, l)
			switch {
			case out2:
			case len(hits) == 0:
				msg := fmt.Sprintf("%s line %d: %s points to no file in the store", p, l.line, l.raw)
				if caseOf != "" {
					msg += fmt.Sprintf(" (%s differs only in case)", caseOf)
				}
				out = append(out, msg)
			case len(hits) > 1:
				out = append(out, fmt.Sprintf("%s line %d: %s is answered by %d files (%s)", p, l.line, l.raw, len(hits), strings.Join(hits, ", ")))
			case caseOf != "":
				out = append(out, fmt.Sprintf("%s line %d: %s differs in case from %s", p, l.line, l.raw, caseOf))
			}
		}
	}
	return out
}
