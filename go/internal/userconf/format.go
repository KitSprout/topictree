package userconf

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The config file's model: one section per store plus a few machine-wide
// sections. Parse reads the sectioned format and the key=value format
// 0.13.x wrote; Render writes the sectioned one. These are pure functions of
// text: reading and writing the file is the caller's.

// Store is one store's section.
type Store struct {
	Name            string
	Folder          string
	Command         string
	ConfirmCommands string
	// ConfirmLine is the 1-based line of confirm_commands in the parsed
	// text, 0 when it is absent.
	ConfirmLine int
}

type item struct {
	key, val string
	pre      []string // comment lines above it
}

type sstore struct {
	Store
	hdr, fpre, cpre, ccpre []string
	folders                []string // every distinct folder the file gave
	cmdKey                 string   // the old key a command came from
	folderKey              string   // the old key that gave the folder, "" for a section's own folder line
}

type sect struct {
	pre   []string
	items []item
}

// File is a parsed config file.
type File struct {
	head, tail []string
	primary    item
	hasPrimary bool
	stores     map[string]*sstore
	secs       map[string]*sect
	warns      []string
	rewrite    bool
	named      []string // every store folder the text gave, used or not
}

const (
	secPr       = "pr"
	secIdentity = "identity"
	secLog      = "log"
	secUnknown  = "unknown"

	carriedHeader = "# Carried over from the file before 0.14.0:"
	oldHeader     = "# TopicTree's settings for this user on this machine (topictree init --dir writes store_dir)."
)

var (
	reStoreNameOK = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	prKeys        = []string{"gh", "gh_config", "glab", "glab_config", "glab_create"}
)

func storeNameOK(n string) bool {
	return len(n) <= 30 && reStoreNameOK.MatchString(n) && n != "all"
}

func isPrKey(k string) bool {
	for _, p := range prKeys {
		if p == k {
			return true
		}
	}
	return false
}

func isAbs(k string) bool {
	return filepath.IsAbs(k) || strings.HasPrefix(k, "/") || strings.HasPrefix(k, `\\`) ||
		(len(k) >= 3 && k[1] == ':' && (k[2] == '\\' || k[2] == '/'))
}

func isHeader(t string) bool {
	return len(t) >= 2 && t[0] == '[' && t[len(t)-1] == ']'
}

func newFile() *File {
	return &File{stores: map[string]*sstore{}, secs: map[string]*sect{}}
}

func (f *File) sec(name string) *sect {
	s := f.secs[name]
	if s == nil {
		s = &sect{}
		f.secs[name] = s
	}
	return s
}

func (f *File) warn(format string, a ...any) {
	f.warns = append(f.warns, fmt.Sprintf(format, a...))
}

type cursor struct {
	kind string // "top", "store", "pr", "identity", "log", "unknown", "other"
	name string // the store's name, or the header text of an unknown header
}

type parser struct {
	f        *File
	old      bool
	cur      cursor
	pending  []string
	seenItem bool
	carried  []string
	seen     map[string]bool
	storeDir string
	sdPre    []string
	oldStore []oldStoreKey
}

// oldStoreKey is a store.<n> or cmd.<n> key, applied once the whole file is
// read so that it overrides a section wherever it stands.
type oldStoreKey struct {
	key, name, val string
	cmd            bool
	pre            []string
}

// Parse reads a config file's text. old is true when the text is the
// key=value format of 0.13.x (no line is a [...] header and some line is a
// setting other than primary); the model is the same either way.
func Parse(text string) (f *File, old bool) {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	old = false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if isHeader(t) {
			old = false
			break
		}
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); !ok || strings.TrimSpace(k) != "primary" {
			old = true
		}
	}
	p := &parser{f: newFile(), old: old, cur: cursor{kind: "top"}, seen: map[string]bool{}}
	for i, l := range lines {
		p.line(i+1, strings.TrimSpace(l))
	}
	p.finish()
	return p.f, old
}

func (p *parser) line(no int, t string) {
	switch {
	case t == "":
		if !p.old && !p.seenItem && len(p.pending) > 0 && p.pending[len(p.pending)-1] != "" {
			p.pending = append(p.pending, "")
		}
	case strings.HasPrefix(t, "#"):
		switch {
		case t == oldHeader:
		case p.old:
			if t != carriedHeader {
				p.carried = append(p.carried, t)
			}
		default:
			p.pending = append(p.pending, t)
		}
	case !p.old && isHeader(t):
		p.header(strings.TrimSpace(t[1 : len(t)-1]))
	default:
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			p.f.warn("line %d is not a setting (no =); kept as a comment: %s", no, t)
			if p.old {
				p.carried = append(p.carried, "# "+t)
			} else {
				p.pending = append(p.pending, "# "+t)
			}
			return
		}
		pre := p.takePre()
		if v = strings.TrimSpace(v); v == "" {
			// an empty value is no setting; its comments move on
			p.pending = append(p.pending, pre...)
			return
		}
		p.assign(no, strings.TrimSpace(k), v, pre)
	}
}

// takePre hands out the comment block above the line being read; a block at
// the top of the file separated from the first line by a blank line becomes
// the file's head instead.
func (p *parser) takePre() []string {
	pre := p.pending
	p.pending = nil
	if !p.seenItem {
		p.seenItem = true
		if n := lastBlank(pre); n >= 0 {
			p.f.head = pre[:n]
			pre = pre[n+1:]
		}
	}
	return pre
}

func lastBlank(ls []string) int {
	for i := len(ls) - 1; i >= 0; i-- {
		if ls[i] == "" {
			return i
		}
	}
	return -1
}

func (p *parser) header(inner string) {
	pre := p.takePre()
	f := p.f
	switch {
	case strings.HasPrefix(inner, `store "`) && strings.HasSuffix(inner, `"`) && len(inner) >= 8:
		name := inner[len(`store "`) : len(inner)-1]
		if storeNameOK(name) {
			s := f.getStore(name)
			s.hdr = append(s.hdr, pre...)
			p.cur = cursor{"store", name}
			return
		}
		f.warn("the header [%s] has an invalid store name; its settings are kept under [unknown]", inner)
		f.sec(secUnknown).pre = append(f.sec(secUnknown).pre, pre...)
		p.cur = cursor{"other", inner}
	case inner == secPr || inner == secIdentity || inner == secLog || inner == secUnknown:
		s := f.sec(inner)
		s.pre = append(s.pre, pre...)
		p.cur = cursor{inner, ""}
	default:
		f.warn("the header [%s] is not known; its settings are kept under [unknown]", inner)
		f.sec(secUnknown).pre = append(f.sec(secUnknown).pre, pre...)
		p.cur = cursor{"other", inner}
	}
}

func (f *File) getStore(name string) *sstore {
	s := f.stores[name]
	if s == nil {
		s = &sstore{}
		s.Name = name
		f.stores[name] = s
	}
	return s
}

// newOldStore is getStore for a store made by an old-style key: converted
// stores get confirm_commands = on.
func (f *File) newOldStore(name string) *sstore {
	s, ok := f.stores[name]
	if !ok {
		s = f.getStore(name)
		s.ConfirmCommands = "on"
	}
	return s
}

func (f *File) setItem(section, key, val string, pre []string) {
	s := f.sec(section)
	for i := range s.items {
		if s.items[i].key == key {
			f.warn("%s is set twice in [%s]; the last value is used", key, section)
			s.items[i].val = val
			s.items[i].pre = append(s.items[i].pre, pre...)
			return
		}
	}
	s.items = append(s.items, item{key, val, pre})
}

func (p *parser) dup(key string) {
	if p.seen[key] {
		p.f.warn("%s is set twice; the last value is used", key)
	}
	p.seen[key] = true
}

func (p *parser) unknown(key, val string, pre []string) {
	f := p.f
	switch p.cur.kind {
	case "store":
		key = `store "` + p.cur.name + `".` + key
	case "pr", "identity":
		key = p.cur.kind + "." + key
	case "other":
		// the header in quotes, so that [x] y.z and [x.y] z stay two keys
		// no = in a key: the line is split at its first =, so = is escaped
		key = strings.ReplaceAll(strconv.Quote(p.cur.name), "=", `\x3d`) + "." + key
	}
	f.warn("unknown key %s; kept under [unknown]", key)
	f.setItem(secUnknown, key, val, pre)
}

// oldKey handles the old-style keys, which keep their old meaning wherever
// they stand.
func (p *parser) oldKey(key, val string, pre []string) bool {
	f := p.f
	rewrite := func() {
		if !p.old {
			f.rewrite = true
		}
	}
	switch {
	case key == "store_dir":
		rewrite()
		if val != "" {
			p.dup(key)
			p.storeDir, p.sdPre = val, pre
			f.named = append(f.named, val)
		}
	case strings.HasPrefix(key, "store."):
		rewrite()
		n := strings.TrimPrefix(key, "store.")
		if !storeNameOK(n) {
			p.unknown(key, val, pre)
		} else {
			p.dup(key)
			p.oldStore = append(p.oldStore, oldStoreKey{key, n, val, false, pre})
			f.named = append(f.named, val)
		}
	case strings.HasPrefix(key, "cmd."):
		rewrite()
		n := strings.TrimPrefix(key, "cmd.")
		if n == "" {
			n = "main"
		}
		if !storeNameOK(n) {
			p.unknown(key, val, pre)
		} else {
			p.dup(key)
			p.oldStore = append(p.oldStore, oldStoreKey{key, n, val, true, pre})
		}
	case strings.HasPrefix(key, "commit_name:"):
		rewrite()
		if dir := strings.TrimPrefix(key, "commit_name:"); !isAbs(dir) {
			p.unknown(key, val, pre)
		} else {
			p.dup(key)
			f.setItem(secIdentity, dir, val, pre)
		}
	case key == "primary":
		if p.cur.kind != "top" {
			rewrite()
		}
		if val != "" {
			p.dup(key)
			f.primary, f.hasPrimary = item{key, val, pre}, true
		}
	case isPrKey(key) && p.cur.kind != "pr":
		rewrite()
		if val != "" {
			p.dup(key)
			f.setItem(secPr, key, val, pre)
		}
	default:
		return false
	}
	return true
}

func (p *parser) assign(no int, key, val string, pre []string) {
	f := p.f
	if p.cur.kind == "store" && (key == "folder" || key == "command" || key == "confirm_commands") {
		s := f.getStore(p.cur.name)
		if val == "" {
			return
		}
		switch key {
		case "folder":
			f.named = append(f.named, val)
			if s.Folder != "" {
				f.warn("store %s has folder set twice", s.Name)
			}
			s.Folder = val
			dupe := false
			for _, d := range s.folders {
				dupe = dupe || d == val
			}
			if !dupe {
				s.folders = append(s.folders, val)
			}
			s.fpre = append(s.fpre, pre...)
		case "command":
			if s.Command != "" {
				f.warn("store %s has command set twice; the last value is used", s.Name)
			}
			s.Command = val
			s.cpre = append(s.cpre, pre...)
		default:
			if s.ConfirmLine != 0 {
				f.warn("store %s has confirm_commands set twice; the last value is used", s.Name)
			}
			s.ConfirmCommands, s.ConfirmLine = val, no
			s.ccpre = append(s.ccpre, pre...)
		}
		return
	}
	if p.cur.kind == "unknown" {
		f.setItem(secUnknown, key, val, pre) // verbatim: never an old-style key
		return
	}
	if p.oldKey(key, val, pre) {
		return
	}
	switch p.cur.kind {
	case "log":
		if val != "" {
			f.setItem(secLog, key, val, pre)
		}
	case "identity":
		if !isAbs(key) {
			p.unknown(key, val, pre)
		} else if val != "" {
			f.setItem(secIdentity, key, val, pre)
		}
	case "pr":
		if isPrKey(key) {
			if val != "" {
				f.setItem(secPr, key, val, pre)
			}
		} else {
			p.unknown(key, val, pre)
		}
	default:
		p.unknown(key, val, pre)
	}
}

func (p *parser) finish() {
	f := p.f
	made := map[string]bool{}
	for _, o := range p.oldStore {
		s, ok := f.stores[o.name]
		if !ok {
			s = f.getStore(o.name)
			s.ConfirmCommands = "on"
			made[o.name] = true
		}
		if o.cmd {
			s.Command, s.cmdKey = o.val, o.key
			s.cpre = append(s.cpre, o.pre...)
		} else {
			s.Folder, s.folders = o.val, []string{o.val}
			s.folderKey = o.key
			s.fpre = append(s.fpre, o.pre...)
		}
	}
	defer func() {
		// a store made only from old keys and without a folder is not a store
		var ns []string
		for n := range made {
			ns = append(ns, n)
		}
		sort.Strings(ns)
		for _, n := range ns {
			if s := f.stores[n]; s.Folder == "" {
				delete(f.stores, n)
				want := "store." + n
				if n == "main" {
					want = "store_dir"
				}
				f.warn("%s has no store folder (no %s); kept under [unknown]", s.cmdKey, want)
				f.setItem(secUnknown, s.cmdKey, s.Command, s.cpre)
			}
		}
	}()
	if p.storeDir != "" {
		same := false
		for _, s := range f.stores {
			if s.Folder != "" && filepath.Clean(s.Folder) == filepath.Clean(p.storeDir) {
				same = true
			}
		}
		switch m := f.stores["main"]; {
		case same:
		case m == nil || m.Folder == "":
			s := f.newOldStore("main")
			s.Folder, s.folders = p.storeDir, []string{p.storeDir}
			s.folderKey = "store_dir"
			s.fpre = append(s.fpre, p.sdPre...)
		case p.old:
			f.warn("store_dir differs from store.main; kept under [unknown]")
			f.setItem(secUnknown, "store_dir", p.storeDir, p.sdPre)
		default:
			m.Folder, m.folders = p.storeDir, []string{p.storeDir}
			m.folderKey = "store_dir"
		}
	}
	if p.old {
		if len(p.carried) > 0 {
			f.head = append([]string{carriedHeader}, p.carried...)
		}
		return
	}
	for len(p.pending) > 0 && p.pending[len(p.pending)-1] == "" {
		p.pending = p.pending[:len(p.pending)-1]
	}
	f.tail = p.pending
}

// Warnings lists what Parse found odd: unknown keys and headers, repeated
// keys, lines without "=".
func (f *File) Warnings() []string { return append([]string(nil), f.warns...) }

// NeedsRewrite is true when a sectioned file held old-style keys (a 0.13.x
// run wrote them after the conversion): the next write moves them into place.
func (f *File) NeedsRewrite() bool { return f.rewrite }

func (f *File) Primary() string { return f.primary.val }

// SetPrimary sets the primary store's name; "" removes it.
func (f *File) SetPrimary(name string) {
	if name == "" {
		f.primary, f.hasPrimary = item{}, false
		return
	}
	f.primary.key, f.primary.val, f.hasPrimary = "primary", name, true
}

// Stores lists the stores by name.
func (f *File) Stores() []Store {
	var out []Store
	for _, n := range f.storeNames() {
		out = append(out, f.stores[n].Store)
	}
	return out
}

func (f *File) storeNames() []string {
	var ns []string
	for n := range f.stores {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

// FolderKey is the old-format key that named a store's folder (store_dir,
// store.<name>), "" when the folder came from the store's own section or the
// store is unknown.
func (f *File) FolderKey(name string) string {
	if s := f.stores[name]; s != nil {
		return s.folderKey
	}
	return ""
}

func (f *File) Store(name string) (Store, bool) {
	s, ok := f.stores[name]
	if !ok {
		return Store{}, false
	}
	return s.Store, true
}

// StoreErr is "" or why the store is refused: a hand-edited file gave it two
// different folders.
func (f *File) StoreErr(name string) string {
	s := f.stores[name]
	if s == nil || len(s.folders) < 2 {
		return ""
	}
	return fmt.Sprintf("store %s has two different folders in the config file: %s", name, strings.Join(s.folders, " and "))
}

// Folders lists every store folder the file names, each once: the stores'
// folders, both folders of a store refused for two (StoreErr), a store_dir
// kept under [unknown] beside a different store main, and a folder a later
// old-style key overrode as the text was read. Chat keeps away from all of
// them.
func (f *File) Folders() []string {
	all := append([]string(nil), f.named...)
	for _, n := range f.storeNames() {
		all = append(all, f.stores[n].folders...)
		all = append(all, f.stores[n].Folder)
	}
	all = append(all, f.Get(secUnknown, "store_dir"))
	var out []string
	seen := map[string]bool{}
	for _, d := range all {
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// PutStore adds a store, or replaces the one of that name in place (its
// comments stay). A name a store cannot have is ignored.
func (f *File) PutStore(s Store) {
	if !storeNameOK(s.Name) {
		return
	}
	cur := f.getStore(s.Name)
	s.ConfirmLine = cur.ConfirmLine
	cur.Store = s
	cur.folders = nil
	cur.folderKey = ""
	if s.Folder != "" {
		cur.folders = []string{s.Folder}
	}
}

// PutStoreFresh is PutStore for a section written anew: the comments that
// stood inside the old section (above its folder, command and
// confirm_commands lines) go; the ones above its header stay.
func (f *File) PutStoreFresh(s Store) {
	if !storeNameOK(s.Name) {
		return
	}
	if cur := f.stores[s.Name]; cur != nil {
		cur.fpre, cur.cpre, cur.ccpre = nil, nil, nil
	}
	f.PutStore(s)
}

func (f *File) RemoveStore(name string) bool {
	if _, ok := f.stores[name]; !ok {
		return false
	}
	delete(f.stores, name)
	return true
}

// RenameStore renames a store, keeping its settings and comments; the primary
// store's name follows. It fails when oldName is missing or newName is taken
// or not a name.
func (f *File) RenameStore(oldName, newName string) bool {
	s := f.stores[oldName]
	if s == nil || f.stores[newName] != nil || !storeNameOK(newName) {
		return false
	}
	delete(f.stores, oldName)
	s.Name = newName
	f.stores[newName] = s
	if f.primary.val == oldName {
		f.primary.val = newName
	}
	return true
}

func (f *File) Get(section, key string) string {
	if s := f.secs[section]; s != nil {
		for _, it := range s.items {
			if it.key == key {
				return it.val
			}
		}
	}
	return ""
}

// Keys lists a section's keys in file order.
func (f *File) Keys(section string) []string {
	var out []string
	if s := f.secs[section]; s != nil {
		for _, it := range s.items {
			if it.val != "" {
				out = append(out, it.key)
			}
		}
	}
	return out
}

// Set sets a key of pr, identity, log or unknown; "" removes it.
func (f *File) Set(section, key, value string) {
	if value == "" {
		f.Unset(section, key)
		return
	}
	s := f.sec(section)
	for i := range s.items {
		if s.items[i].key == key {
			s.items[i].val = value
			return
		}
	}
	s.items = append(s.items, item{key: key, val: value})
}

// Unset removes a key and the comments above it, and reports whether it was
// there.
func (f *File) Unset(section, key string) bool {
	s := f.secs[section]
	if s == nil {
		return false
	}
	for i := range s.items {
		if s.items[i].key == key {
			s.items = append(s.items[:i], s.items[i+1:]...)
			return true
		}
	}
	return false
}

func lines(pre []string, ls ...string) string {
	var b strings.Builder
	for _, l := range append(append([]string(nil), pre...), ls...) {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// Render writes the sectioned format: machine-wide keys, [unknown], the
// stores by name, then [pr], [identity], [log]; empty sections and values are
// left out.
func (f *File) Render() string {
	var blocks []string
	if len(f.head) > 0 {
		blocks = append(blocks, lines(f.head))
	}
	// the comments of a section left out as empty move to the next block
	var carry []string
	add := func(pre []string, body string) {
		if body == "" {
			carry = append(carry, pre...)
			return
		}
		blocks = append(blocks, lines(carry)+body)
		carry = nil
	}
	if f.hasPrimary && f.primary.val != "" {
		add(nil, lines(f.primary.pre, "primary = "+f.primary.val))
	}
	section := func(name string) {
		s := f.secs[name]
		if s == nil {
			return
		}
		var b strings.Builder
		for _, it := range s.items {
			if it.val != "" {
				b.WriteString(lines(it.pre, it.key+" = "+it.val))
			}
		}
		if b.Len() == 0 {
			add(s.pre, "")
		} else {
			add(nil, lines(s.pre, "["+name+"]")+b.String())
		}
	}
	// [unknown] comes before the stores: 0.13.x appends its keys at the end
	// of the file, where they must land in a section that reads them
	section(secUnknown)
	for _, n := range f.storeNames() {
		s := f.stores[n]
		var b strings.Builder
		// a store refused for two folders keeps both lines, the folder in
		// use last, so that the refusal stays until the user keeps one
		fpre := s.fpre
		for _, d := range s.otherFolders() {
			b.WriteString(lines(fpre, "folder = "+d))
			fpre = nil
		}
		for _, kv := range []struct {
			k, v string
			pre  []string
		}{{"folder", s.Folder, fpre}, {"command", s.Command, s.cpre}, {"confirm_commands", s.ConfirmCommands, s.ccpre}} {
			if kv.v != "" {
				b.WriteString(lines(kv.pre, kv.k+" = "+kv.v))
			}
		}
		if b.Len() == 0 {
			add(s.hdr, "")
		} else {
			add(nil, lines(s.hdr, `[store "`+n+`"]`)+b.String())
		}
	}
	for _, name := range []string{secPr, secIdentity, secLog} {
		section(name)
	}
	if tail := append(carry, f.tail...); len(tail) > 0 {
		blocks = append(blocks, lines(tail))
	}
	return strings.Join(blocks, "\n")
}

// Pairs lists every setting as sorted section\x00key\x00value triples (a
// store's section is `store "n"`, the machine-wide keys' is empty).
func (f *File) Pairs() []string {
	var out []string
	add := func(sec, k, v string) {
		if v != "" {
			out = append(out, sec+"\x00"+k+"\x00"+v)
		}
	}
	if f.hasPrimary {
		add("", "primary", f.primary.val)
	}
	for n, s := range f.stores {
		sec := `store "` + n + `"`
		add(sec, "folder", s.Folder)
		for _, d := range s.otherFolders() {
			add(sec, "folder", d)
		}
		add(sec, "command", s.Command)
		add(sec, "confirm_commands", s.ConfirmCommands)
	}
	for name, s := range f.secs {
		for _, it := range s.items {
			add(name, it.key, it.val)
		}
	}
	sort.Strings(out)
	return out
}

// mainAlone says whether store main is written as the one store without a
// name (store_dir) in the 0.13.x format, as 0.13.x wrote it: no other store
// has a folder. Beside others it keeps its name: 0.13.x selects a store by
// its name only, and holds no second store beside one without a name.
func (f *File) mainAlone() bool {
	for _, n := range f.storeNames() {
		if n != "main" && f.stores[n].Folder != "" {
			return false
		}
	}
	return true
}

// RenderOld writes the 0.13.x key=value format (the conversion reversed) and
// lists what it cannot hold: confirm_commands, the [log] keys, and the short
// command of store main written without a name.
func (f *File) RenderOld() (text string, dropped []string) {
	ls := []string{oldHeader}
	// unknown keys come first: 0.13.x keeps the last value of a key, so one
	// of ours that reads like a real key never shadows it
	for _, it := range f.secs[secUnknown].itemsOrNil() {
		ls = append(ls, it.key+"="+it.val)
	}
	if f.hasPrimary && f.primary.val != "" {
		ls = append(ls, "primary="+f.primary.val)
	}
	unnamedMain := f.mainAlone()
	for _, n := range f.storeNames() {
		s := f.stores[n]
		if s.Folder != "" {
			if n == "main" && unnamedMain {
				ls = append(ls, "store_dir="+s.Folder)
			} else {
				ls = append(ls, "store."+n+"="+s.Folder)
			}
		}
		switch {
		case s.Command != "" && n == "main" && unnamedMain:
			// 0.13.x reads cmd.=<word> as a store named "" and refuses it
			dropped = append(dropped, `[store "main"] command `+s.Command+` (0.13 gives store main, saved without a name, no short command of its own; `+s.Command+` stays and runs as topictree, which reaches store main, as tt does)`)
		case s.Command != "":
			ls = append(ls, "cmd."+n+"="+s.Command)
		}
		if s.ConfirmCommands != "" {
			dropped = append(dropped, `[store "`+n+`"] confirm_commands`)
		}
	}
	for _, it := range f.secs[secPr].itemsOrNil() {
		ls = append(ls, it.key+"="+it.val)
	}
	for _, it := range f.secs[secIdentity].itemsOrNil() {
		ls = append(ls, "commit_name:"+it.key+"="+it.val)
	}
	for _, it := range f.secs[secLog].itemsOrNil() {
		dropped = append(dropped, "[log] "+it.key)
	}
	return strings.Join(ls, "\n") + "\n", dropped
}

func (s *sect) itemsOrNil() []item {
	if s == nil {
		return nil
	}
	var out []item
	for _, it := range s.items {
		if it.val != "" {
			out = append(out, it)
		}
	}
	return out
}

// otherFolders are the folders of a store refused for two besides the one in
// use.
func (s *sstore) otherFolders() []string {
	if len(s.folders) < 2 {
		return nil
	}
	var out []string
	for _, d := range s.folders {
		if d != s.Folder {
			out = append(out, d)
		}
	}
	return out
}
