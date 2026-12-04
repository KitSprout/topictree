package main

import (
	"sort"
	"strconv"
	"strings"
)

// A list file is a Markdown file in the lists folder, so the store's own
// editor can open it. A line that starts with "-" after its indentation is a
// value line:
//
//	- <value>: <one-line definition> (was: <old>, …) (retired)
//
// Headings, other text, blank lines, code blocks and a frontmatter block are
// the file's own. A value indented deeper than the value above it is that
// value's child. The topic tree's file nests as deep as the tree has closed
// levels; in any other list a nested value is a value like the others.

// ListValue is one value of a list file.
type ListValue struct {
	Name     string
	Def      string
	Was      []string // earlier names, read as this value
	Retired  bool     // still valid on what holds it; refused on new writes
	Line     int
	Depth    int // 1 at the left margin
	Parent   *ListValue
	Children []*ListValue
}

// ListFile is a list file as read.
type ListFile struct {
	Path    string // from the store's top folder
	Missing bool   // no such file: the list counts as empty
	NotRead string // why the file is not read, when something stands in the way
	Values  []*ListValue
	Top     []*ListValue
}

// Lookup finds a value by its name or by one of its earlier names.
func (f *ListFile) Lookup(name string) *ListValue {
	for _, v := range f.Values {
		if v.Name == name {
			return v
		}
	}
	for _, v := range f.Values {
		if contains(v.Was, name) {
			return v
		}
	}
	return nil
}

// readListFile reads one list file, from the folder the process is in. levels
// holds the tree's closed levels for the tree's file, and is nil for any
// other list.
func readListFile(rel string, levels []string) (*ListFile, []Problem) {
	lf := &ListFile{Path: rel}
	var ps []Problem
	add := func(line int, code string, args ...any) {
		ps = append(ps, newProblem(rel, line, code, args...))
	}
	text, missing, notPlain := readPlain(rel)
	if kind, size := src.stat(rel); notPlain == "" && kind == "file" && size > maxListSize {
		notPlain = rel + " holds " + strconv.FormatInt(size, 10) + " bytes, and a list file holds at most " + strconv.Itoa(maxListSize)
	}
	if notPlain != "" {
		add(1, "list-not-plain", notPlain)
		lf.NotRead = notPlain
		return lf, ps
	}
	if missing {
		lf.Missing = true
		return lf, ps
	}
	type open struct {
		indent int
		v      *ListValue
	}
	var stack []open
	nameAt := map[string]int{} // a current name -> its line
	wasAt := map[string]int{}  // an earlier name -> its line
	// A line that is not read takes the lines nested under it along.
	skipIndent, skipLine := -1, 0
	tabs, spaces, mixed := false, false, false
	inCode, inFront := false, false
	for i, raw := range strings.Split(text, "\n") {
		n := i + 1
		line := strings.TrimRight(raw, " \t")
		body := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(body)]
		if strings.Trim(body, "-") == "" && len(body) >= 3 && indent == "" {
			// a rule, or the line that opens or closes a frontmatter block
			if n == 1 {
				inFront = true
			} else if inFront {
				inFront = false
			}
			continue
		}
		if inFront {
			continue
		}
		if strings.HasPrefix(body, "```") || strings.HasPrefix(body, "~~~") {
			inCode = !inCode
			continue
		}
		if inCode || !strings.HasPrefix(body, "-") {
			continue
		}
		tabs = tabs || strings.Contains(indent, "\t")
		spaces = spaces || strings.Contains(indent, " ")
		if tabs && spaces && !mixed {
			add(n, "list-indent")
			mixed = true
		}
		width := len(indent)
		if skipIndent >= 0 {
			if width > skipIndent {
				add(n, "list-under", skipLine)
				continue
			}
			skipIndent = -1
		}
		skip := func() { skipIndent, skipLine = width, n }
		if !strings.HasPrefix(body, "- ") {
			add(n, "list-line")
			skip()
			continue
		}
		name, def, colon := strings.Cut(body[2:], ":")
		name, def = strings.TrimSpace(name), strings.TrimSpace(def)
		if !reSlug.MatchString(name) {
			if colon {
				add(n, "list-value", name)
			} else {
				add(n, "list-line")
			}
			skip()
			continue
		}
		if first, dup := nameAt[name]; dup {
			add(n, "list-twice", name, first)
			skip()
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= width {
			stack = stack[:len(stack)-1]
		}
		if levels != nil && len(stack)+1 > len(levels) {
			add(n, "list-deep", strings.Join(levels, " > "))
			skip()
			continue
		}
		v := &ListValue{Name: name, Line: n, Depth: len(stack) + 1}
		// The line's ending: (was: …), then (retired).
		if strings.HasSuffix(def, "(retired)") {
			v.Retired = true
			def = strings.TrimSpace(strings.TrimSuffix(def, "(retired)"))
		}
		if j := strings.LastIndex(def, "(was:"); j >= 0 && strings.HasSuffix(def, ")") && !strings.ContainsAny(def[j+1:len(def)-1], "()") {
			for _, w := range splitList(def[j+len("(was:") : len(def)-1]) {
				switch first, again := wasAt[w]; {
				case !reSlug.MatchString(w):
					add(n, "list-was-name", w)
				case again:
					add(n, "list-was-twice", w, first)
				default:
					wasAt[w] = n
					v.Was = append(v.Was, w)
				}
			}
			def = strings.TrimSpace(def[:j])
			if strings.HasSuffix(def, "(retired)") {
				v.Retired = true
				add(n, "list-order")
				def = strings.TrimSpace(strings.TrimSuffix(def, "(retired)"))
			}
		}
		v.Def = def
		if def == "" {
			add(n, "list-no-def", name)
		}
		nameAt[name] = n
		if len(stack) > 0 {
			v.Parent = stack[len(stack)-1].v
			v.Parent.Children = append(v.Parent.Children, v)
		} else {
			lf.Top = append(lf.Top, v)
		}
		lf.Values = append(lf.Values, v)
		stack = append(stack, open{width, v})
	}
	for _, v := range lf.Values {
		for _, w := range v.Was {
			if at, current := nameAt[w]; current {
				add(v.Line, "list-was-value", w, at)
			}
		}
	}
	return lf, ps
}

// Lists holds a store's list files: the topic tree's closed levels, each list
// field's values and the owner values.
type Lists struct {
	Tree   *ListFile
	Owner  *ListFile
	Fields map[string]*ListFile // by field name
}

// loadLists reads the list files a store's settings declare, and reports the
// files in the lists folder that no declaration names. Nothing is read when
// the lists folder lies in a path that is not read.
func loadLists(s *Settings) (*Lists, []Problem) {
	ls := &Lists{Fields: map[string]*ListFile{}}
	var ps []Problem
	declared := map[string]bool{}
	files := map[string]*ListFile{} // two fields may read one file
	read := func(name string, levels []string) *ListFile {
		declared[name+".md"] = true
		if lf := files[name]; lf != nil && levels == nil {
			return lf
		}
		var lf *ListFile
		switch {
		case s.Lists == "":
			// a store without a lists folder does not use lists
			lf = &ListFile{Path: name + ".md", NotRead: noListsFolder}
		default:
			var p []Problem
			lf, p = readListFile(s.Lists+name+".md", levels)
			ps = append(ps, p...)
		}
		if levels == nil {
			files[name] = lf
		}
		return lf
	}
	ls.Tree = read(s.Levels[0], s.Levels)
	for _, f := range s.Fields {
		if f.Type == "list" {
			ls.Fields[f.Name] = read(strings.TrimSuffix(f.ListFile(), ".md"), nil)
		}
	}
	if of, ok := ls.Fields["owner"]; ok {
		ls.Owner = of // a store's own owner field has the same file, so the same values
	} else {
		ls.Owner = read("owner", nil)
	}
	// Which files are declared is only known when the settings could be read
	// and the tree's levels are right; a field that is left out still names
	// its file.
	dir := strings.TrimSuffix(s.Lists, "/")
	if s.Lists == "" || s.Broken || s.LevelsBad || !plainDir(dir) {
		return ls, ps
	}
	var names []string
	ents, _ := src.entries(dir)
	for _, e := range ents {
		n := e.name
		if e.kind == "dir" || strings.HasPrefix(n, ".") || declared[n] || s.LeftOut[strings.TrimSuffix(n, ".md")] {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		ps = append(ps, newProblem(s.Lists+n, 1, "list-undeclared"))
	}
	return ls, ps
}

// missing lists the declared list files that are not there, by path; each
// counts as an empty list.
func (ls *Lists) missing() []string {
	var out []string
	add := func(lf *ListFile) {
		if lf != nil && lf.Missing && !contains(out, lf.Path) {
			out = append(out, lf.Path)
		}
	}
	add(ls.Tree)
	add(ls.Owner)
	for _, lf := range ls.Fields {
		add(lf)
	}
	sort.Strings(out)
	return out
}
