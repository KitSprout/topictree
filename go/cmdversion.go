package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type commandVersion struct {
	Entry string
	Files map[string]string
}

func versionOf(c *userCommand, l launch) (commandVersion, error) {
	files, err := countedCommandBlobs(c, l)
	if err != nil {
		return commandVersion{}, err
	}
	entry := commandEntryDigest(c)
	return commandVersion{Entry: hex.EncodeToString(entry[:]), Files: files}, nil
}

func (v commandVersion) key() string {
	h := sha256.New()
	fmt.Fprintf(h, "%q\n", v.Entry)
	for _, path := range slices.Sorted(maps.Keys(v.Files)) {
		fmt.Fprintf(h, "%q %q\n", path, v.Files[path])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (v commandVersion) describe() string {
	return v.describeFiles(0, "\n")
}

func (v commandVersion) describeFiles(blobLength int, separator string) string {
	var lines []string
	for _, path := range slices.Sorted(maps.Keys(v.Files)) {
		shown := path
		if hasControl(shown) || blobLength != 0 && strings.ContainsAny(shown, " ,\"") {
			shown = strconv.QuoteToASCII(shown)
		}
		blob := v.Files[path]
		if blobLength != 0 {
			blob = short(blob, blobLength)
		}
		lines = append(lines, shown+" "+blob)
	}
	return strings.Join(lines, separator)
}

func countedFiles(c *userCommand, l launch) ([]string, error) {
	files, err := countedCommandBlobs(c, l)
	return slices.Sorted(maps.Keys(files)), err
}

func countedCommandBlobs(c *userCommand, l launch) (map[string]string, error) {
	if c.Source == "local" {
		return nil, nil
	}
	candidates := commandFileCandidates(c, l)
	if len(candidates) == 0 {
		return nil, nil
	}
	head, err := commandsGit("-C", l.StoreDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("cannot check command files at HEAD: %w", err)
	}
	head = strings.TrimSpace(head)
	if !fullID(head) {
		return nil, fmt.Errorf("Git did not return the commit id for HEAD")
	}
	files := make(map[string]string)
	for _, path := range slices.Sorted(maps.Keys(candidates)) {
		what := commandFileLabel(l, path)
		entry, err := commandTreeAt(l.StoreDir, head, path)
		if err != nil {
			return nil, fmt.Errorf("cannot check %s: %w", what, err)
		}
		if c.Commit != "" && c.Commit != head {
			snapshot, err := commandTreeAt(l.StoreDir, c.Commit, path)
			if err != nil {
				return nil, fmt.Errorf("cannot check %s: %w", what, err)
			}
			if snapshot != entry {
				return nil, fmt.Errorf("%s changed since the command was read. Run it again", what)
			}
		}
		if modeKind(entry.mode) == "file" && entry.kind == "blob" {
			files[path] = entry.id
		} else if candidates[path] {
			return nil, fmt.Errorf("%s is not a tracked plain file at HEAD", what)
		}
	}
	return files, nil
}

// A candidate is required when it is an executable resolved inside the store.
// Other words only count when they name tracked plain files.
func commandFileCandidates(c *userCommand, l launch) map[string]bool {
	paths := make(map[string]bool)
	add := func(path string, required bool) {
		if rel := storeCommandPath(l.StoreDir, path); rel != "" {
			paths[rel] = paths[rel] || required
		}
	}
	add(commandExecutablePath(l.StoreDir, l.Program), true)
	path := l.PathUsed
	for _, env := range l.Env {
		key, value, _ := strings.Cut(env, "=")
		if commandEnvKey(key) == "PATH" {
			path = value
		}
	}
	words := c.Run
	if c.Sh != "" {
		words = literalShellWords(c.Sh)
	}
	for i, word := range words {
		base := l.Dir
		runProgram := c.Sh == "" && i == 0
		if runProgram {
			base = l.StoreDir
		}
		file := word
		if !filepath.IsAbs(file) {
			file = filepath.Join(base, file)
			if c.Sh == "" && !runProgram && base != l.StoreDir {
				add(filepath.Join(l.StoreDir, word), false)
			}
		}
		add(file, false)
		if !runProgram || l.Program == "" {
			program := findCommandPathProgram(word, base, path)
			add(commandExecutablePath(l.StoreDir, program), true)
		}
	}
	return paths
}

func storeCommandPath(storeDir, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	rel, err := filepath.Rel(storeDir, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func commandExecutablePath(storeDir, path string) string {
	if path == "" || filepath.Clean(path) == path && storeCommandPath(storeDir, path) != "" {
		return path
	}
	// An absolute program can reach the store through an alias outside it.
	// It can also contain a parent component after a symlink, which means
	// its lexical path would name a different executable.
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	base, err := filepath.EvalSymlinks(storeDir)
	if err == nil {
		if rel := storeCommandPath(base, resolved); rel != "" {
			return filepath.Join(storeDir, filepath.FromSlash(rel))
		}
	}
	return resolved
}

func findCommandPathProgram(word, base, path string) string {
	if !filepath.IsLocal(word) || word == "." || relativeProgram(word) {
		return ""
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(base, dir)
		}
		if resolved, err := exec.LookPath(filepath.Join(dir, word)); err == nil {
			return resolved
		}
	}
	return ""
}

func commandTreeAt(dir, commit, path string) (commandTreeEntry, error) {
	out, err := commandsGit("-C", dir, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", commit, "--", path)
	if err != nil || out == "" {
		return commandTreeEntry{}, err
	}
	return parseCommandTreeEntry(out, path)
}

func commandFileLabel(l launch, path string) string {
	if path == storeCommandPath(l.StoreDir, l.Program) {
		return fmt.Sprintf("run program %q", path)
	}
	return fmt.Sprintf("command file %q", path)
}

const shellWordSeparators = " \t\r\n;|&<>()"

// Look for literal words without expanding shell syntax. Substitutions are
// skipped as a unit so words inside them do not become separate candidates.
func literalShellWords(line string) []string {
	var words []string
	for i := 0; i < len(line); {
		if strings.ContainsRune(shellWordSeparators, rune(line[i])) {
			i++
			continue
		}
		if line[i] == '#' {
			_, rest, _ := strings.Cut(line[i:], "\n")
			i = len(line) - len(rest)
			continue
		}
		var word strings.Builder
		var quote byte
		literal := true
		for i < len(line) {
			ch := line[i]
			if quote == 0 && strings.ContainsRune(shellWordSeparators, rune(ch)) {
				break
			}
			switch {
			case ch == quote && quote != 0:
				quote = 0
			case quote == 0 && (ch == '\'' || ch == '"'):
				quote = ch
			case ch == '\\' && i+1 < len(line) && shellQuotedEscape(quote, line[i+1]):
				i++
				if line[i] != '\n' {
					word.WriteByte(line[i])
				}
			case quote != '\'' && ch == '$' && i+1 < len(line) && (line[i+1] == '(' || line[i+1] == '{'):
				literal = false
				i = shellExpansionEnd(line, i+1)
			case quote != '\'' && ch == '`':
				literal = false
				i = shellExpansionEnd(line, i)
			default:
				word.WriteByte(ch)
			}
			i++
		}
		if s := word.String(); literal && quote == 0 && s != "" && !strings.ContainsAny(s, "$*?[]`") {
			words = append(words, s)
		}
	}
	return words
}

func shellQuotedEscape(quote, next byte) bool {
	return quote == 0 || quote == '"' && strings.ContainsRune("$`\"\\\n", rune(next))
}

func shellExpansionEnd(line string, start int) int {
	open := line[start]
	close := byte('`')
	if open == '(' {
		close = ')'
	} else if open == '{' {
		close = '}'
	}
	depth := 1
	var quote byte
	for i := start + 1; i < len(line); i++ {
		ch := line[i]
		switch {
		case ch == '\\' && i+1 < len(line) && shellQuotedEscape(quote, line[i+1]):
			i++
		case ch == quote && quote != 0:
			quote = 0
		case quote == 0 && (ch == '\'' || ch == '"'):
			quote = ch
		case quote == 0 && ch == close:
			depth--
			if depth == 0 {
				return i
			}
		case quote == 0 && ch == open:
			depth++
		}
	}
	return len(line) - 1
}
