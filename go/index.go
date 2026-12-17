package main

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"topictree/internal/atomicfile"
)

// The kept index: what each file of the store gives that other files depend
// on (its facts), and maps from a key to the files that give it, tied to one
// commit. It answers the lookups a write asks (lookups.go) without asking
// every file. It lives in the shared git folder, .git/topictree/index/,
// beside the scan cache:
//
//   - 256 map shards: each key's values (mostly paths), the key's shard chosen
//     by the hash of the key. A key held by more than 1,024 files is split
//     into 64 pieces by the hash of the value; the keys of the highest number
//     of a series and of a kind's records by time are split by the value's
//     leading part, so their top piece is read alone.
//   - 256 fact shards: each file's facts, the shard chosen by the hash of the
//     path.
//   - a manifest: the format, the binary's source, the commit, the counts and
//     the name of every shard file. Shard files are named by the hash of their
//     content: an update writes new shards, then the manifest by one rename,
//     then removes the shards it replaced, so a reader that holds no lock
//     reads one manifest and the shards it names.
//
// Every use moves the maps from the manifest's commit to the commit asked
// about (git diff-tree), reading only the files that changed. A missing,
// unreadable or unreachable commit, another binary, or a change of
// topictree.yaml or of a list file builds the index again from every file,
// and says so in one line. The file is no security boundary: whoever can
// write it can as well replace the binary the hooks run beside it.

const (
	indexFormat = "topictree index 2"
	indexShards = 256
	indexPieces = 64
	splitMark   = "\x00split"
)

// indexSplitAt: a key held by more files than this is split into pieces.
var indexSplitAt = 1024

const maxIndexSplitAt = 1 << 20

// ixStore is the index at one commit: its manifest, and the shards read so
// far.
type ixStore struct {
	dir     string // "" for an index built in memory only
	commit  string
	source  string
	shards  int
	pieces  int
	splitAt int
	mapName []string // each map shard's file name, "" for one not written yet
	factNam []string
	maps    map[int]map[string][]string
	facts   map[int]map[string]*fileFacts
	dirty   map[int]bool // map shards changed since read
	fdirty  map[int]bool
	err     error // a shard the manifest names could not be read
}

// newIxStore is an empty index of the current counts.
func newIxStore(dir string) *ixStore {
	x := &ixStore{dir: dir, source: srcsum, shards: indexShards, pieces: indexPieces, splitAt: indexSplitAt}
	x.mapName, x.factNam = make([]string, x.shards), make([]string, x.shards)
	x.maps, x.facts = map[int]map[string][]string{}, map[int]map[string]*fileFacts{}
	x.dirty, x.fdirty = map[int]bool{}, map[int]bool{}
	for i := 0; i < x.shards; i++ {
		x.maps[i], x.facts[i] = map[string][]string{}, map[string]*fileFacts{}
	}
	return x
}

// openIxStore reads the manifest of the index kept in a folder.
func openIxStore(dir string) (*ixStore, string) {
	b, err := os.ReadFile(filepath.Join(dir, "manifest"))
	if err != nil {
		return nil, "none was kept"
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) == 0 || lines[0] != indexFormat {
		return nil, "it was kept in another format"
	}
	x := &ixStore{dir: dir, maps: map[int]map[string][]string{}, facts: map[int]map[string]*fileFacts{}, dirty: map[int]bool{}, fdirty: map[int]bool{}}
	var shards, pieces int
	for _, l := range lines[1:] {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "source":
			x.source = v
		case "commit":
			x.commit = v
		case "shards", "pieces", "split":
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return nil, "it cannot be read"
			}
			switch k {
			case "shards":
				shards = n
			case "pieces":
				pieces = n
			default:
				x.splitAt = n
			}
		case "m":
			x.mapName = append(x.mapName, v)
		case "f":
			x.factNam = append(x.factNam, v)
		}
	}
	switch {
	case x.source != srcsum:
		return nil, "it was kept by another version of topictree"
	case shards != indexShards || pieces != indexPieces || x.splitAt <= 0 || x.splitAt > maxIndexSplitAt ||
		len(x.mapName) != indexShards || len(x.factNam) != indexShards || !fullID(x.commit):
		return nil, "it cannot be read"
	}
	x.shards, x.pieces = indexShards, indexPieces
	return x, ""
}

func shardOf(key string, n int) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % uint32(n))
}

// ---- the shards' encoding: lengths as unsigned varints, then the bytes

type ixWriter struct{ b []byte }

func (w *ixWriter) num(n int)    { w.b = binary.AppendUvarint(w.b, uint64(n)) }
func (w *ixWriter) str(s string) { w.num(len(s)); w.b = append(w.b, s...) }

type ixReader struct {
	b   []byte
	bad bool
}

func (r *ixReader) num() int {
	v, k := binary.Uvarint(r.b)
	if k <= 0 || v > uint64(len(r.b))*8+1<<20 {
		r.bad, r.b = true, nil
		return 0
	}
	r.b = r.b[k:]
	return int(v)
}

func (r *ixReader) str() string {
	n := r.num()
	if n > len(r.b) {
		r.bad, r.b = true, nil
		return ""
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

func encodeMapShard(m map[string][]string) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	w := &ixWriter{}
	w.num(len(keys))
	for _, k := range keys {
		w.str(k)
		w.num(len(m[k]))
		for _, v := range m[k] {
			w.str(v)
		}
	}
	return w.b
}

func decodeMapShard(b []byte) (map[string][]string, bool) {
	r := &ixReader{b: b}
	m := map[string][]string{}
	for n := r.num(); n > 0 && !r.bad; n-- {
		k := r.str()
		vs := make([]string, 0, min(r.num(), len(r.b)))
		for j := cap(vs); j > 0 && !r.bad; j-- {
			vs = append(vs, r.str())
		}
		m[k] = vs
	}
	return m, !r.bad && len(r.b) == 0
}

func encodeFactShard(m map[string]*fileFacts) []byte {
	paths := make([]string, 0, len(m))
	for p := range m {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	w := &ixWriter{}
	w.num(len(paths))
	for _, p := range paths {
		m[p].encode(w)
	}
	return w.b
}

func decodeFactShard(b []byte) (map[string]*fileFacts, bool) {
	r := &ixReader{b: b}
	m := map[string]*fileFacts{}
	for n := r.num(); n > 0 && !r.bad; n-- {
		f := decodeFacts(r)
		m[f.path] = f
	}
	return m, !r.bad && len(r.b) == 0
}

// ---- reading and changing the shards

func (x *ixStore) mapShard(i int) map[string][]string {
	if m := x.maps[i]; m != nil {
		return m
	}
	m := map[string][]string{}
	if x.dir != "" && x.mapName[i] != "" {
		b, err := os.ReadFile(filepath.Join(x.dir, x.mapName[i]))
		ok := false
		if err == nil {
			m, ok = decodeMapShard(b)
		}
		if !ok && x.err == nil {
			x.err = fmt.Errorf("%s cannot be read", x.mapName[i])
		}
	}
	x.maps[i] = m
	return m
}

func (x *ixStore) factShard(i int) map[string]*fileFacts {
	if m := x.facts[i]; m != nil {
		return m
	}
	m := map[string]*fileFacts{}
	if x.dir != "" && x.factNam[i] != "" {
		b, err := os.ReadFile(filepath.Join(x.dir, x.factNam[i]))
		ok := false
		if err == nil {
			m, ok = decodeFactShard(b)
		}
		if !ok && x.err == nil {
			x.err = fmt.Errorf("%s cannot be read", x.factNam[i])
		}
	}
	x.facts[i] = m
	return m
}

// raw gives a key's own entry: its values, or, for a split key, the mark
// and its pieces.
func (x *ixStore) raw(key string) []string { return x.mapShard(shardOf(key, x.shards))[key] }

func (x *ixStore) setRaw(key string, vs []string) {
	i := shardOf(key, x.shards)
	m := x.mapShard(i)
	if len(vs) == 0 {
		delete(m, key)
	} else {
		m[key] = vs
	}
	x.dirty[i] = true
}

// ordered says whether a key is split by its values' leading part: the
// highest number of a series, a kind's records by time.
func ordered(key string) bool {
	return strings.HasPrefix(key, "h\x1f") || strings.HasPrefix(key, "d\x1f")
}

// pieceOf names the piece of a split key that holds a value.
func (x *ixStore) pieceOf(key, v string) string {
	switch {
	case strings.HasPrefix(key, "h\x1f"):
		return v[:min(len(v), numberWidth-3)] // a thousand numbers
	case strings.HasPrefix(key, "d\x1f"):
		return v[:min(len(v), 7)] // a month
	}
	return fmt.Sprintf("%02x", shardOf(v, x.pieces))
}

func pieceKey(key, piece string) string { return key + "\x1d" + piece }

// piecesOf gives a split key's pieces in order, nil for a key that is not split.
func (x *ixStore) piecesOf(key string) []string {
	r := x.raw(key)
	if len(r) == 0 || r[0] != splitMark {
		return nil
	}
	return r[1:]
}

// values gives every value of a key, in order.
func (x *ixStore) values(key string) []string {
	r := x.raw(key)
	if len(r) == 0 || r[0] != splitMark {
		return r
	}
	var out []string
	for _, p := range r[1:] {
		out = append(out, x.raw(pieceKey(key, p))...)
	}
	sort.Strings(out)
	return out
}

// insert adds a value to a sorted list once.
func insert(vs []string, v string) []string {
	i := sort.SearchStrings(vs, v)
	if i < len(vs) && vs[i] == v {
		return vs
	}
	vs = append(vs, "")
	copy(vs[i+1:], vs[i:])
	vs[i] = v
	return vs
}

func remove(vs []string, v string) []string {
	i := sort.SearchStrings(vs, v)
	if i < len(vs) && vs[i] == v {
		return append(vs[:i:i], vs[i+1:]...)
	}
	return vs
}

func (x *ixStore) add(key, v string) {
	r := x.raw(key)
	if ordered(key) || (len(r) > 0 && r[0] == splitMark) {
		p := x.pieceOf(key, v)
		pk := pieceKey(key, p)
		x.setRaw(pk, insert(append([]string{}, x.raw(pk)...), v))
		if len(r) == 0 {
			r = []string{splitMark}
		}
		x.setRaw(key, append([]string{splitMark}, insert(append([]string{}, r[1:]...), p)...))
		return
	}
	vs := insert(append([]string{}, r...), v)
	if len(vs) <= x.splitAt {
		x.setRaw(key, vs)
		return
	}
	// More files than one entry holds: the key is split into pieces.
	x.setRaw(key, []string{splitMark})
	for _, w := range vs {
		x.add(key, w)
	}
}

func (x *ixStore) drop(key, v string) {
	r := x.raw(key)
	if len(r) == 0 || r[0] != splitMark {
		x.setRaw(key, remove(append([]string{}, r...), v))
		return
	}
	p := x.pieceOf(key, v)
	pk := pieceKey(key, p)
	left := remove(append([]string{}, x.raw(pk)...), v)
	x.setRaw(pk, left)
	if len(left) == 0 {
		ps := remove(append([]string{}, r[1:]...), p)
		if len(ps) == 0 {
			x.setRaw(key, nil)
		} else {
			x.setRaw(key, append([]string{splitMark}, ps...))
		}
	}
}

// factsAt gives a file's facts, nil when the index holds none for it.
func (x *ixStore) factsAt(path string) *fileFacts {
	return x.factShard(shardOf(path, x.shards))[path]
}

// put takes a file's facts in place of those it had: nil for a file gone.
func (x *ixStore) put(path string, f *fileFacts) {
	old := x.factsAt(path)
	for _, e := range old.entryList() {
		x.drop(e[0], e[1])
	}
	for _, e := range f.entryList() {
		x.add(e[0], e[1])
	}
	i := shardOf(path, x.shards)
	if f == nil {
		delete(x.factShard(i), path)
	} else {
		x.factShard(i)[path] = f
	}
	x.fdirty[i] = true
}

// save writes the shards changed and then the manifest; a failure leaves the
// index as it was.
func (x *ixStore) save() error {
	if x.dir == "" || x.err != nil {
		return x.err
	}
	if err := os.MkdirAll(x.dir, 0o755); err != nil {
		return err
	}
	var old []string
	write := func(prefix string, i int, data []byte, names []string) error {
		sum := sha1.Sum(data)
		name := fmt.Sprintf("%s%03d-%s", prefix, i, hex.EncodeToString(sum[:10]))
		if name == names[i] {
			return nil
		}
		if err := atomicfile.Write(filepath.Join(x.dir, name), data, 0o644); err != nil {
			return err
		}
		if names[i] != "" {
			old = append(old, names[i])
		}
		names[i] = name
		return nil
	}
	for i := 0; i < x.shards; i++ {
		if x.dirty[i] || x.mapName[i] == "" {
			if err := write("m", i, encodeMapShard(x.mapShard(i)), x.mapName); err != nil {
				return err
			}
		}
		if x.fdirty[i] || x.factNam[i] == "" {
			if err := write("f", i, encodeFactShard(x.factShard(i)), x.factNam); err != nil {
				return err
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nsource %s\ncommit %s\nshards %d\npieces %d\nsplit %d\n", indexFormat, x.source, x.commit, x.shards, x.pieces, x.splitAt)
	for _, n := range x.mapName {
		b.WriteString("m " + n + "\n")
	}
	for _, n := range x.factNam {
		b.WriteString("f " + n + "\n")
	}
	if err := atomicfile.Write(filepath.Join(x.dir, "manifest"), []byte(b.String()), 0o644); err != nil {
		return err
	}
	x.dirty, x.fdirty = map[int]bool{}, map[int]bool{}
	// An index of this process at another commit, kept in this folder, reads
	// the shards it names that are about to go: it reads its shards when
	// asked, and a check compares two commits.
	named := map[string]bool{}
	for _, n := range append(append([]string{}, x.mapName...), x.factNam...) {
		named[n] = true
	}
	for _, o := range ixAt {
		if o == x || o.dir != x.dir || o.err != nil {
			continue
		}
		for i := range o.mapName {
			if !named[o.mapName[i]] {
				o.mapShard(i)
			}
		}
		for i := range o.factNam {
			if !named[o.factNam[i]] {
				o.factShard(i)
			}
		}
	}
	for _, n := range old {
		_ = os.Remove(filepath.Join(x.dir, n))
	}
	// Shard files no manifest names: left by a save that stopped halfway.
	if ents, err := os.ReadDir(x.dir); err == nil && len(ents) > 2*x.shards+1 {
		named := map[string]bool{"manifest": true}
		for _, n := range append(append([]string{}, x.mapName...), x.factNam...) {
			named[n] = true
		}
		for _, e := range ents {
			if !named[e.Name()] && !strings.HasSuffix(e.Name(), ".tmp") {
				_ = os.Remove(filepath.Join(x.dir, e.Name()))
			}
		}
	}
	return nil
}

// allFacts gives every file's facts, by path.
func (x *ixStore) allFacts() []*fileFacts {
	var out []*fileFacts
	for i := 0; i < x.shards; i++ {
		for _, f := range x.factShard(i) {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// entries gives every key with its values, split keys joined: what the
// maps hold, to compare two indexes.
func (x *ixStore) entries() map[string][]string {
	out := map[string][]string{}
	for i := 0; i < x.shards; i++ {
		for k, vs := range x.mapShard(i) {
			if strings.Contains(k, "\x1d") {
				continue
			}
			if len(vs) > 0 && vs[0] == splitMark {
				out[k] = x.values(k)
			} else {
				out[k] = vs
			}
		}
	}
	return out
}
