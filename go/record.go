package main

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// A record as TopicTree writes it: a YAML header between two "---" lines,
// then the text. TopicTree writes each record normalized (LF, no byte order
// mark, NFC), its lists in block form, and every value so that a YAML reader
// of either version reads the text that was written.

// draft is a record about to be written: its kind, its keys and its text.
type draft struct {
	Kind  string
	Test  bool
	one   map[string]string   // the keys that hold one value
	many  map[string][]string // the keys that hold a list
	clear []string            // the keys the record clears
	Body  string
}

func newDraft(kind string) *draft {
	return &draft{Kind: kind, one: map[string]string{}, many: map[string][]string{}}
}

// The values a YAML 1.1 or 1.2 reader would read as something other than the
// text written: the words for true, false and nothing, numbers in every base,
// dates and times, and the two merge and value marks.
var reYAMLTyped = []*regexp.Regexp{
	regexp.MustCompile(`^(?i:y|n|yes|no|true|false|on|off|null|~)$`),
	regexp.MustCompile(`^[-+]?(0b[01_]+|0o?[0-7_]+|0x[0-9a-fA-F_]+|[0-9][0-9_]*)$`),
	regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9])+(\.[0-9_]*)?$`),
	regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9][0-9_]*(\.[0-9_]*)?)([eE][-+]?[0-9]+)?$`),
	regexp.MustCompile(`^[-+]?\.(?i:inf)$|^\.(?i:nan)$`),
	regexp.MustCompile(`^[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}([Tt \t][0-9:.Zz \t+-]*)?$`),
	regexp.MustCompile(`^(<<|=)$`),
}

// plainSafe says whether a value can be written without quotes and still be
// read as the same text.
func plainSafe(v string) bool {
	if v == "" || v != strings.TrimSpace(v) {
		return false
	}
	if strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(v[0])) {
		return false
	}
	if strings.Contains(v, ": ") || strings.Contains(v, " #") || strings.HasSuffix(v, ":") {
		return false
	}
	if strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return false
	}
	for _, re := range reYAMLTyped {
		if re.MatchString(v) {
			return false
		}
	}
	return true
}

// yamlScalar writes one value of a header.
func yamlScalar(v string) string {
	if plainSafe(v) {
		return v
	}
	return yamlQuoted(v)
}

// yamlQuoted writes a value in double quotes, escaped as YAML reads it back.
func yamlQuoted(v string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case unicode.IsControl(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// The keys whose values are TopicTree's own fixed forms, written as they are.
var fixedFormKeys = []string{"op"}

// render writes the record: id, time, kind and host; session and test; the
// kind's own keys in the order kindKeys lists them; the store's
// fields in the order the settings declare them; clear; then the text.
func (d *draft) render(id, tm, host, session, job string, s *Settings) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %s\ntime: %s\nkind: %s\nhost: %s\n", id, tm, d.Kind, yamlScalar(host))
	if session != "" {
		b.WriteString("session: " + yamlScalar(session) + "\n")
	}
	if job != "" {
		b.WriteString("job: " + yamlScalar(job) + "\n")
	}
	if d.Test {
		b.WriteString("test: yes\n")
	}
	put := func(key string) {
		if vs := d.many[key]; len(vs) > 0 {
			b.WriteString(yamlScalar(key) + ":\n")
			for _, v := range vs {
				b.WriteString("  - " + yamlScalar(v) + "\n")
			}
			return
		}
		switch v := d.one[key]; {
		case v == "":
		case contains(fixedFormKeys, key) || reID.MatchString(v):
			b.WriteString(key + ": " + v + "\n")
		default:
			b.WriteString(yamlScalar(key) + ": " + yamlScalar(v) + "\n")
		}
	}
	for _, k := range kindKeys[d.Kind] {
		put(k)
	}
	for _, f := range fieldsOf(d.Kind, s) {
		put(f.Name)
	}
	if len(d.clear) > 0 {
		b.WriteString("clear:\n")
		for _, k := range d.clear {
			b.WriteString("  - " + yamlScalar(k) + "\n")
		}
	}
	b.WriteString("---\n")
	if d.Body != "" {
		b.WriteString(d.Body + "\n")
	}
	return b.String()
}

// allocID makes a record id in the store's local time: the time, the host and
// four hex digits. Under the lock, a second record of the same host in the
// same second gets the next number after the last one, so ids sort in the
// order they were written; the first starts at a random number, or at 0000
// under the test clock.
func (sto *Store) allocID(host string) (id, tm, rel string) {
	for {
		now, fixed := clock()
		local := now.In(sto.Settings.Loc)
		prefix := local.Format("20060102-150405") + "-" + host + "-"
		// records/ in format 2; format 3's records folder from paths; a
		// page's id in a store without one is still kept apart from the pages'
		recs := sto.Settings.Records
		dir := recs + local.Format("2006-01") + "/" + local.Format("02")
		start := -1
		if same, _ := filepath.Glob(filepath.Join(dir, prefix+"????.md")); recs != "" && len(same) > 0 {
			max := 0
			for _, f := range same {
				h := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), prefix), ".md")
				if v, err := strconv.ParseUint(h, 16, 16); err == nil && int(v) > max {
					max = int(v)
				}
			}
			start = max + 1
		}
		switch {
		case start >= 0:
		case fixed:
			start = 0
		default:
			start = rand.IntN(0x8000) // leave room above a random start
		}
		// An id that a record or a page of the store holds already is passed over:
		// a page made in this second took one, and no record file shows it.
		for sto.Cat != nil && start <= 0xffff {
			id := prefix + fmt.Sprintf("%04x", start)
			if !sto.Cat.indexed().holders(id).taken() {
				break
			}
			start++
		}
		if start > 0xffff {
			if fixed {
				die("the test clock's second holds every id already. Nothing written.")
			}
			time.Sleep(time.Until(now.Truncate(time.Second).Add(time.Second)))
			continue
		}
		id = prefix + fmt.Sprintf("%04x", start)
		return id, local.Format("2006-01-02T15:04:05"), dir + "/" + id + ".md"
	}
}
