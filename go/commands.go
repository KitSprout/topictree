package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"

	"go.yaml.in/yaml/v3"
)

const (
	defaultCommandsFile = "commands.yaml"
	maxCommandsSize     = 256 * 1024
)

// userCommand is a checked definition. File is relative to the store for a
// repository command and absolute for a local command.
// Omit empty fields from its JSON encoding to preserve existing entry digests
// when an optional field is added.
type userCommand struct {
	Word, About, Usage, Help string            `json:",omitempty"`
	Args                     []cmdArg          `json:",omitempty"`
	Examples                 []cmdExample      `json:",omitempty"`
	Run                      []string          `json:",omitempty"`
	Sh                       string            `json:",omitempty"`
	Ask                      bool              `json:",omitempty"`
	Env                      map[string]string `json:",omitempty"`
	Cwd                      string            `json:",omitempty"`
	OS                       []string          `json:",omitempty"`
	Source                   string            `json:",omitempty"` // repository or local
	File                     string            `json:",omitempty"`
	Commit                   string            `json:"-"` // the full commit id when read at HEAD
}

type cmdArg struct {
	Name, About string `json:",omitempty"`
	Required    bool   `json:",omitempty"`
}

type cmdExample struct {
	Run, About string `json:",omitempty"`
}

type commandSet struct {
	Cmds                 map[string]*userCommand
	Unavailable          map[string]*userCommand // valid definitions refused on this OS
	Refused              map[string]string
	Problems             []Problem
	DiskDiff             map[string]string // new, changed or removed relative to HEAD
	localRefusal         string
	settingsReadProblems []Problem
	workingCopyProblems  map[Problem]bool // additional diagnostics included by check
}

func isBuiltinWord(w string) bool { return commands[w] }

func reservedCommandWord(w string) bool {
	return isBuiltinWord(w) || w == helpOptionsWord
}

func localCommandsFile() string {
	if config := userconf.Path(); config != "" {
		return filepath.Join(filepath.Dir(config), defaultCommandsFile)
	}
	return ""
}

type commandDefinition struct {
	line   int
	values []*yaml.Node
	cmd    *userCommand
	reason string
}

type commandFile struct {
	path               string
	definitions        map[string]*commandDefinition
	problems           []Problem
	refusal            string
	unreadable         bool
	settingsUnreadable bool
}

// loadCommands runs in the selected store's folder. The other version of the
// repository file contributes differences, while the local file is read once.
func loadCommands(agent bool) commandSet {
	return loadCommandsWithLocal(agent, readLocalCommands(), false)
}

func loadCommandsWithLocal(agent bool, local commandFile, checkDraft bool) commandSet {
	head := readRepositoryCommands(true)
	disk := readRepositoryCommands(false)
	active, other := disk, head
	if agent {
		active, other = head, disk
	}
	set := commandSet{
		Cmds: map[string]*userCommand{}, Refused: map[string]string{}, DiskDiff: map[string]string{},
		Unavailable: map[string]*userCommand{}, Problems: active.problems,
	}
	if agent && checkDraft && len(disk.problems) != 0 {
		draftProblems := introduced(head.problems, disk.problems)
		set.workingCopyProblems = make(map[Problem]bool, len(draftProblems))
		for _, p := range draftProblems {
			set.workingCopyProblems[p] = true
		}
		set.Problems = append(set.Problems, draftProblems...)
	} else if other.unreadable && !slices.Contains(set.Problems, other.problems[0]) {
		set.Problems = append(set.Problems, other.problems...)
	}
	for _, file := range []commandFile{active, other} {
		if file.settingsUnreadable {
			set.settingsReadProblems = append(set.settingsReadProblems, file.problems...)
		}
	}
	if !head.unreadable && !disk.unreadable {
		for word, d := range disk.definitions {
			if h := head.definitions[word]; h == nil {
				set.DiskDiff[word] = "new"
			} else if head.path != disk.path || !sameCommandDefinition(h, d) {
				set.DiskDiff[word] = "changed"
			}
		}
		for word := range head.definitions {
			if disk.definitions[word] == nil {
				set.DiskDiff[word] = "removed"
			}
		}
	}

	set.localRefusal = local.refusal
	local.validateCwds()
	set.Problems = append(set.Problems, local.problems...)
	for _, f := range []commandFile{active, local} {
		for word, entry := range f.definitions {
			if entry.reason != "" {
				set.Refused[word] = entry.reason
			} else if oses := entry.cmd.OS; len(oses) != 0 && !contains(oses, runtime.GOOS) {
				set.Refused[word] = fmt.Sprintf("the command is not offered on %s", runtime.GOOS)
				set.Unavailable[word] = entry.cmd
			} else {
				set.Cmds[word] = entry.cmd
			}
		}
	}
	for word, entry := range local.definitions {
		if reservedCommandWord(word) {
			continue
		}
		if repo := active.definitions[word]; repo != nil {
			set.Refused[word] = fmt.Sprintf("command collision between %q and %q", active.path, local.path)
			delete(set.Unavailable, word)
			set.Problems = append(set.Problems,
				newProblem(active.path, repo.line, "command-collision", word, local.path),
				newProblem(local.path, entry.line, "command-collision", word, active.path))
		} else if active.unreadable && set.Refused[word] == "" {
			set.Refused[word] = "a collision cannot be ruled out because the repository commands could not be read"
		}
	}
	for word := range set.Refused {
		delete(set.Cmds, word)
	}
	sortProblems(set.Problems)
	return set
}

func sameCommandDefinition(a, b *commandDefinition) bool {
	if a.cmd != nil && b.cmd != nil {
		left, right := *a.cmd, *b.cmd
		left.Commit, right.Commit = "", ""
		return reflect.DeepEqual(left, right)
	}
	if a.reason != b.reason || len(a.values) != len(b.values) {
		return false
	}
	for i, node := range a.values {
		if !sameCommandNode(node, b.values[i]) {
			return false
		}
	}
	return true
}

// Refused entries still have disk differences. Ignore location and comments
// while comparing their YAML, even when it cannot describe a valid command.
func sameCommandNode(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Tag != b.Tag || a.Value != b.Value || a.Anchor != b.Anchor ||
		a.Style&yaml.TaggedStyle != b.Style&yaml.TaggedStyle || len(a.Content) != len(b.Content) {
		return false
	}
	for i, node := range a.Content {
		if !sameCommandNode(node, b.Content[i]) {
			return false
		}
	}
	return true
}

func unreadableCommands(path string, err error) commandFile {
	return commandFile{
		path: path, unreadable: true,
		problems: []Problem{newProblem(path, 1, "commands-unreadable", err.Error())},
	}
}

func unreadableCommandSettings(err error) commandFile {
	file := unreadableCommands(settingsFile, err)
	file.settingsUnreadable = true
	return file
}

func commandsSettingsUnreadable(p Problem) bool {
	switch p.Code {
	case "yaml", "documents", "top", "format-not3":
		return true
	}
	return false
}

func readRepositoryCommands(committed bool) commandFile {
	commit := ""
	read := func(path string, limit int64) (string, error) { return commandsDiskRead(".", path, limit) }
	if committed {
		out, err := commandsGit("rev-parse", "HEAD")
		if err != nil {
			return unreadableCommands(settingsFile, err)
		}
		commit = strings.TrimSpace(out)
		if !fullID(commit) {
			return unreadableCommands(settingsFile, errors.New("Git did not resolve HEAD to a commit id"))
		}
		read = func(path string, limit int64) (string, error) { return readCommittedCommandsFile(commit, path, limit) }
	}
	text, err := read(settingsFile, maxListSize)
	if err != nil {
		return unreadableCommandSettings(err)
	}
	s := defaultSettings()
	decodeSettings(s, normalizeText([]byte(text)))
	for _, p := range s.Problems {
		if p.Code == "commands-unreadable" {
			return commandFile{path: settingsFile, problems: []Problem{p}, unreadable: true}
		}
		if commandsSettingsUnreadable(p) {
			return unreadableCommandSettings(errors.New(p.Msg))
		}
	}
	if s.FormatBad || s.NewerFormat != "" {
		return unreadableCommandSettings(errors.New("the settings format is invalid"))
	}
	path := s.CommandsPath()
	text, err = read(path, maxCommandsSize)
	return parseRepositoryCommands(text, err, path, commit)
}

func parseRepositoryCommands(text string, err error, path, commit string) commandFile {
	file := parseCommandFile(text, err, "repository", path, commit)
	file.validateCwds()
	return file
}

func readLocalCommands() commandFile {
	path, text, err := readLocalCommandsFile()
	return parseCommandFile(text, err, "local", path, "")
}

func localCommandsInStore(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return false
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return false
	}
	inStore := func(dir string) bool {
		for {
			if isStoreFolder(dir) {
				return true
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return false
			}
			dir = parent
		}
	}
	if inStore(dir) {
		return true
	}
	resolved, err := filepath.EvalSymlinks(dir)
	return err == nil && resolved != dir && inStore(resolved)
}

func readLocalCommandsFile() (path, text string, err error) {
	path = localCommandsFile()
	if path == "" {
		return "", "", os.ErrNotExist
	}
	// The user's config folder is a system-provided base. Check TopicTree's
	// own folder as well as the file before opening anything under it.
	dir, file := filepath.Split(path)
	dir = filepath.Clean(dir)
	text, err = commandsDiskRead(filepath.Dir(dir), filepath.Base(dir)+"/"+file, maxCommandsSize)
	return path, text, err
}

// These readers stand in for the disk and Git in loader tests.
var (
	commandsDiskRead = readDiskCommandsFile
	commandsGit      = func(args ...string) (string, error) {
		out, stderr, err := gitCmd(0, nil, args...)
		if err != nil {
			return "", fmt.Errorf("git %s: %s", args[0], gitrun.FirstLine(stderr, err))
		}
		return out, nil
	}
)

func readCommittedCommandsFile(commit, path string, limit int64) (string, error) {
	parts := strings.Split(path, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		out, err := commandsGit("--literal-pathspecs", "ls-tree", "-z", "--full-tree", commit, "--", p)
		if err != nil {
			return "", err
		}
		if out == "" {
			return "", os.ErrNotExist
		}
		entry, err := parseCommandTreeEntry(out, p)
		if err != nil {
			return "", err
		}
		if i < len(parts)-1 {
			if entry.mode != "040000" || entry.kind != "tree" {
				return "", fmt.Errorf("%q is not a plain folder", p)
			}
		} else if modeKind(entry.mode) != "file" || entry.kind != "blob" {
			return "", fmt.Errorf("%q is not a plain file", p)
		}
	}
	spec := commit + ":" + path
	size, err := commandsGit("cat-file", "-s", spec)
	if err != nil {
		return "", err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(size), 10, 64)
	if err != nil || n < 0 {
		return "", fmt.Errorf("Git did not return the size of %q", path)
	}
	if n > limit {
		return "", commandFileTooLarge(path, limit)
	}
	text, err := commandsGit("show", spec)
	if err == nil && int64(len(text)) != n {
		return "", fmt.Errorf("Git returned incomplete contents for %q", path)
	}
	return text, err
}

type commandTreeEntry struct{ mode, kind, id string }

func parseCommandTreeEntry(out, path string) (commandTreeEntry, error) {
	meta, name, _ := strings.Cut(out, "\t")
	fields := strings.Fields(meta)
	if name != path+"\x00" || len(fields) != 3 || !fullID(fields[2]) {
		return commandTreeEntry{}, fmt.Errorf("Git did not return the tree entry for %q", path)
	}
	return commandTreeEntry{mode: fields[0], kind: fields[1], id: fields[2]}, nil
}

func commandFileTooLarge(path string, limit int64) error {
	return fmt.Errorf("%q exceeds %d bytes", path, limit)
}

// commandPathInfo walks each component without following symlinks or junctions.
func commandPathInfo(base, path string, folder bool) (os.FileInfo, error) {
	parts := strings.Split(path, "/")
	var info os.FileInfo
	for i, part := range parts {
		base = filepath.Join(base, part)
		var err error
		info, err = os.Lstat(base)
		if err != nil {
			return nil, err
		}
		if folder || i < len(parts)-1 {
			if kindOfMode(info.Mode()) != "dir" {
				return nil, fmt.Errorf("%q is not a plain folder", base)
			}
		} else if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%q is not a plain file", base)
		}
	}
	return info, nil
}

func readDiskCommandsFile(base, path string, limit int64) (string, error) {
	info, err := commandPathInfo(base, path, false)
	if err != nil {
		return "", err
	}
	if info.Size() > limit {
		return "", commandFileTooLarge(path, limit)
	}
	f, err := os.Open(filepath.Join(base, filepath.FromSlash(path)))
	if err != nil {
		// The file existed at the path check, so even a disappearance is a read failure.
		return "", fmt.Errorf("opening %q: %v", path, err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, opened) {
		return "", fmt.Errorf("%q changed while opening it", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return "", commandFileTooLarge(path, limit)
	}
	return string(b), err
}

func parseCommandFile(text string, err error, source, file, commit string) commandFile {
	f := commandFile{path: file}
	if errors.Is(err, os.ErrNotExist) {
		return f
	}
	if source == "local" && localCommandsInStore(file) {
		f.refusal = fmt.Sprintf("local commands file %q is inside a TopicTree store folder", file)
		f.problems = []Problem{newProblem(file, 1, "command-local-in-store")}
		return f
	}
	if err != nil {
		return unreadableCommands(file, err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return f
		}
		return unreadableCommands(file, err)
	}
	var second yaml.Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected one YAML document")
		}
		return unreadableCommands(file, err)
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" && !written(root) {
		return f
	}
	if !commandNodeIs(root, yaml.MappingNode, "!!map") {
		return unreadableCommands(file, errors.New("expected a map of command words"))
	}
	f.definitions = map[string]*commandDefinition{}
	for i := 0; i < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		word := key.Value
		if key.Kind != yaml.ScalarNode {
			f.problems = append(f.problems, newProblem(file, key.Line, "command-invalid", word, "a command key must be a text word"))
			continue
		}
		code := "command-invalid"
		if prev := f.definitions[word]; prev != nil {
			prev.values = append(prev.values, value)
			prev.cmd = nil
			prev.reason = "duplicate command word"
			if reservedCommandWord(word) {
				code = "command-builtin-name"
				prev.reason = "the word is a built-in command"
			}
			f.problems = append(f.problems, newProblem(file, key.Line, code, word, prev.reason))
			continue
		}
		entry := &commandDefinition{line: key.Line, values: []*yaml.Node{value}}
		f.definitions[word] = entry
		switch {
		case reservedCommandWord(word):
			code = "command-builtin-name"
			entry.reason = "the word is a built-in command"
		case !commandNodeIs(key, yaml.ScalarNode, "!!str"):
			entry.reason = "a command key must be a text word"
		case !reCmdWord.MatchString(word):
			entry.reason = "use at most 20 lowercase letters, digits or hyphens, starting with a letter"
		default:
			c := &userCommand{Word: word, Source: source, File: file, Commit: commit}
			if err := decodeCommand(c, value); err != nil {
				entry.reason = err.Error()
			} else {
				entry.cmd = c
			}
		}
		if entry.reason != "" {
			f.problems = append(f.problems, newProblem(file, key.Line, code, word, entry.reason))
		}
	}
	return f
}

func decodeCommand(c *userCommand, node *yaml.Node) error {
	err := commandMapping(node, "the entry", func(key string, value *yaml.Node) (err error) {
		switch key {
		case "about":
			c.About, err = commandLine(value, key)
		case "usage":
			c.Usage, err = commandLine(value, key)
			if err == nil && !commandInvocation(c.Usage, c.Word) {
				err = fmt.Errorf("usage must start with %q", c.Word)
			}
		case "help":
			c.Help, err = commandText(value, key)
		case "args":
			c.Args, err = commandItems(value, key, decodeCommandArg)
		case "examples":
			c.Examples, err = commandItems(value, key, func(v *yaml.Node) (cmdExample, error) { return decodeCommandExample(v, c.Word) })
		case "run":
			c.Run, err = commandStrings(value, key)
			if err == nil && (len(c.Run) == 0 || strings.TrimSpace(c.Run[0]) == "") {
				err = errors.New("run must name a program as its first item")
			}
		case "sh":
			c.Sh, err = commandText(value, key)
			if err == nil && strings.TrimSpace(c.Sh) == "" {
				err = errors.New("sh must name a shell command")
			}
		case "ask":
			c.Ask, err = commandBool(value, key)
		case "env":
			c.Env, err = decodeCommandEnv(value)
		case "cwd":
			c.Cwd, err = decodeCommandCwd(value)
		case "os":
			c.OS, err = decodeCommandOS(value)
		default:
			err = fmt.Errorf("unknown key %q", key)
		}
		return err
	})
	if err != nil {
		return err
	}
	if c.About == "" {
		return errors.New("about is required")
	}
	if (c.Run == nil) == (c.Sh == "") {
		return errors.New("write exactly one of run and sh")
	}
	return nil
}

func decodeCommandArg(n *yaml.Node) (cmdArg, error) {
	var arg cmdArg
	err := commandMapping(n, "an item of args", func(key string, v *yaml.Node) (err error) {
		switch key {
		case "name":
			arg.Name, err = commandLine(v, "args.name")
		case "about":
			arg.About, err = commandText(v, "args.about")
		case "required":
			arg.Required, err = commandBool(v, "args.required")
		default:
			err = fmt.Errorf("unknown args key %q", key)
		}
		return err
	})
	if err == nil && (arg.Name == "" || strings.TrimSpace(arg.About) == "") {
		err = errors.New("each argument needs a name and about")
	}
	return arg, err
}

func decodeCommandExample(n *yaml.Node, word string) (cmdExample, error) {
	var example cmdExample
	err := commandMapping(n, "an item of examples", func(key string, v *yaml.Node) (err error) {
		switch key {
		case "run":
			example.Run, err = commandLine(v, "examples.run")
		case "about":
			example.About, err = commandText(v, "examples.about")
		default:
			err = fmt.Errorf("unknown examples key %q", key)
		}
		return err
	})
	if err == nil && !commandInvocation(example.Run, word) {
		err = fmt.Errorf("each examples.run must start with %q", word)
	}
	return example, err
}

var reCommandEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func decodeCommandEnv(n *yaml.Node) (map[string]string, error) {
	env := map[string]string{}
	seen := map[string]bool{}
	err := commandMapping(n, "env", func(name string, v *yaml.Node) error {
		upper := strings.ToUpper(name)
		switch {
		case !reCommandEnvName.MatchString(name):
			return fmt.Errorf("invalid env name %q", name)
		case strings.HasPrefix(upper, "TOPICTREE_"), strings.HasPrefix(upper, "TT_"), upper == claudeSessionVar, contains(agentVars, upper):
			return fmt.Errorf("reserved env name %q", name)
		case seen[upper]:
			return fmt.Errorf("duplicate env name %q", name)
		}
		seen[upper] = true
		value, err := commandText(v, "env values")
		if err != nil {
			return err
		}
		env[name] = value
		return nil
	})
	return env, err
}

func decodeCommandCwd(n *yaml.Node) (string, error) {
	cwd, err := commandLine(n, "cwd")
	if err != nil {
		return "", err
	}
	if cwd != "." && !commandRelativePath(strings.TrimPrefix(cwd, "./")) {
		return "", errors.New("cwd must be a relative folder path inside the store")
	}
	return cwd, nil
}

// validateCwds runs in the selected store after the command file is parsed.
func (f *commandFile) validateCwds() {
	for word, entry := range f.definitions {
		if entry.cmd == nil || entry.cmd.Cwd == "" {
			continue
		}
		if _, err := commandPathInfo(".", entry.cmd.Cwd, true); err != nil {
			entry.reason = fmt.Sprintf("cwd must name an existing plain folder inside the store: %v", err)
			entry.cmd = nil
			f.problems = append(f.problems, newProblem(f.path, entry.line, "command-invalid", word, entry.reason))
		}
	}
}

func decodeCommandOS(n *yaml.Node) ([]string, error) {
	const bad = "os must be a non-empty list of unique darwin, linux or windows values"
	oses, err := commandStrings(n, "os")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, os := range oses {
		if !contains([]string{"darwin", "linux", "windows"}, os) || seen[os] {
			return nil, errors.New(bad)
		}
		seen[os] = true
	}
	if len(oses) == 0 {
		return nil, errors.New(bad)
	}
	return oses, nil
}

func commandRelativePath(path string) bool {
	if !insidePath(path) || !filepath.IsLocal(filepath.FromSlash(path)) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if last := part[len(part)-1]; last == '.' || last == ' ' {
			return false
		}
	}
	return true
}

func commandInvocation(line, word string) bool {
	return strings.HasPrefix(line, word) && word != "" && strings.Fields(line)[0] == word
}

func commandNodeIs(n *yaml.Node, kind yaml.Kind, tag string) bool {
	return n.Kind == kind && n.Tag == tag && n.Anchor == "" && n.Style&yaml.TaggedStyle == 0
}

func commandMapping(n *yaml.Node, field string, visit func(string, *yaml.Node) error) error {
	if !commandNodeIs(n, yaml.MappingNode, "!!map") {
		return fmt.Errorf("%s must be a map", field)
	}
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		k := n.Content[i]
		if !commandNodeIs(k, yaml.ScalarNode, "!!str") {
			return fmt.Errorf("%s keys must be text", field)
		}
		if seen[k.Value] {
			return fmt.Errorf("duplicate key %q in %s", k.Value, field)
		}
		seen[k.Value] = true
		if err := visit(k.Value, n.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

func commandItems[T any](n *yaml.Node, field string, decode func(*yaml.Node) (T, error)) ([]T, error) {
	if !commandNodeIs(n, yaml.SequenceNode, "!!seq") {
		return nil, fmt.Errorf("%s must be a list", field)
	}
	items := make([]T, 0, len(n.Content))
	for _, child := range n.Content {
		item, err := decode(child)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func commandStrings(n *yaml.Node, field string) ([]string, error) {
	return commandItems(n, field, func(v *yaml.Node) (string, error) {
		return commandText(v, fmt.Sprintf("an item of %s", field))
	})
}

func commandText(n *yaml.Node, field string) (string, error) {
	if !commandNodeIs(n, yaml.ScalarNode, "!!str") || strings.ContainsRune(n.Value, 0) {
		return "", fmt.Errorf("%s must be text without NUL characters", field)
	}
	return n.Value, nil
}

func commandLine(n *yaml.Node, field string) (string, error) {
	text, err := commandText(n, field)
	if err != nil {
		return "", err
	}
	lineBreak := strings.IndexFunc(text, func(r rune) bool {
		return r == '\r' || r == '\n' || r == '\u0085' || r == '\u2028' || r == '\u2029'
	})
	if strings.TrimSpace(text) == "" || lineBreak >= 0 {
		return "", fmt.Errorf("%s must be one non-empty line", field)
	}
	return text, nil
}

func commandBool(n *yaml.Node, field string) (bool, error) {
	if !commandNodeIs(n, yaml.ScalarNode, "!!bool") {
		return false, fmt.Errorf("%s must be true or false", field)
	}
	return strings.EqualFold(n.Value, "true"), nil
}
