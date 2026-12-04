package main

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The refusal scan, remembered by content. A file's scan depends only
// on its text, the kinds that pass outside and inside a decision's Words, the
// patterns this binary carries and the store's own (refuse.add); each
// such combination is scanned once and its result kept in
// .git/topictree/scan-cache, which the commands and the
// hooks of a store folder share. Records are add-only, so nearly every file a
// command reads was scanned before, by this call or an earlier one, and the
// result is the same as a new scan would give. The file is no security
// boundary: whoever can write it can as well replace the binary the hooks run
// beside it.

// scanCacheMax: a cache file larger than this is dropped and built again.
const scanCacheMax = 16 << 20

type leakResult struct {
	line int // 0: no line looks like a key, a password or personal data
	kind string
}

type scanCache struct {
	ready bool
	path  string // "": no cache (a test build, or no git folder)
	known map[string]leakResult
	fresh []string // lines for the file, written by flush
}

var scans scanCache

// scanKey names one scan: the binary's source, the store's own patterns
// (refuse.add), the kinds that pass outside and inside a decision's Words,
// and the text.
func scanKey(text string, outside, inside map[string]bool) string {
	h := sha1.New()
	for _, part := range []string{srcsum, storePatternsKey, kindsKey(outside), kindsKey(inside), text} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func kindsKey(m map[string]bool) string {
	var ks []string
	for k, on := range m {
		if on {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	return strings.Join(ks, "\x1f")
}

// load reads the cache file once per process. A build without a source sum
// (go test) keeps no cache, since its patterns may change under one name.
func (c *scanCache) load() {
	if c.ready {
		return
	}
	c.ready, c.known = true, map[string]leakResult{}
	if srcsum == "dev" || os.Getenv("TT_NO_SCAN_CACHE") != "" {
		return
	}
	d := commonGitDir()
	if d == "" {
		return
	}
	c.path = filepath.Join(d, "topictree", "scan-cache")
	fi, err := os.Stat(c.path)
	if err != nil {
		return
	}
	if fi.Size() > scanCacheMax {
		_ = os.Remove(c.path)
		return
	}
	if b, err := os.ReadFile(c.path); err == nil {
		c.known = parseScanCache(b)
	}
}

// parseScanCache reads the cache file's lines: key, line, kind.
func parseScanCache(b []byte) map[string]leakResult {
	known := map[string]leakResult{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.SplitN(l, "\t", 3)
		if len(f) != 3 || len(f[0]) != 40 {
			continue // a line cut short by another process's write is passed over
		}
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 0 || (n == 0) != (f[2] == "") || (f[2] != "" && !refusalKinds[f[2]]) {
			continue // the parts disagree, or the kind is no kind this binary reports
		}
		known[f[0]] = leakResult{n, f[2]}
	}
	return known
}

// leak gives the first line of a text that looks like a key, a password or
// personal data, with its kind, from the cache or by scanning it.
func (c *scanCache) leak(text string, outside, inside map[string]bool) leakResult {
	c.load()
	key := scanKey(text, outside, inside)
	if r, ok := c.known[key]; ok {
		return r
	}
	n, k := firstLeak(text, outside, inside)
	r := leakResult{n, k}
	c.known[key] = r
	if c.path != "" {
		c.fresh = append(c.fresh, key+"\t"+strconv.Itoa(n)+"\t"+k)
	}
	return r
}

// flush appends what this process scanned, in one write; a failure only
// means the next call scans again.
func (c *scanCache) flush() {
	if len(c.fresh) == 0 || c.path == "" {
		return
	}
	data := []byte(strings.Join(c.fresh, "\n") + "\n")
	c.fresh = nil
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(c.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(data)
	_ = f.Close()
}

// firstLeak scans a text line by line: outside passes everywhere but in a
// decision's Words, where inside passes.
func firstLeak(text string, outside, inside map[string]bool) (int, string) {
	inWords, header := false, 0
	for i, line := range strings.Split(text, "\n") {
		switch {
		case i == 0 && line == "---":
			header = 1
		case header == 1 && line == "---":
			header = 2
		case header == 2 && strings.HasPrefix(line, "## "):
			inWords = strings.TrimSpace(line[3:]) == "Words"
		}
		a := outside
		if inWords {
			a = inside
		}
		if k := lineKind(line, a); k != "" {
			return i + 1, k
		}
	}
	return 0, ""
}
