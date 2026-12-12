package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"

	"go.yaml.in/yaml/v3"
)

// topictree chat [<arguments>…] starts the user's assistant program in the
// folder this machine's chat.yaml names, beside TopicTree's config file:
//
//	dir: ~/notes      # absolute, or starting with ~/
//	run: [claude]     # the program and its fixed leading arguments
//
// Every argument after chat goes to the program unchanged. chat is taken as
// the first word of a call before anything else looks at the call: it needs
// no store, takes no lock and sets nothing up, since on Unix the program
// replaces this process (deferred cleanup would not run).

const chatFile = "chat.yaml"

const chatExample = "dir: ~/notes\nrun: [claude]"

// chatRemovedVars are the variables that describe the TopicTree call they
// are set in. Inherited into the session they would make every topictree call
// there think it runs in that call (refuse confirm as nested, work in a fixed
// store, mark its commits as TopicTree's own and confirmed, keep no usage
// line, keep a debug log the user asked for one call only), so the program
// does not get them; the user's own settings (TOPICTREE_LOCK_WAIT,
// TOPICTREE_GH…, TOPICTREE_GLAB…) stay. Git's location variables
// (gitrun.LocationEnv) are dropped as well, by chatRemoved: inherited, they
// would point the session's git at the repository of this call instead of the
// one its folder is in. The user's other git settings (GIT_SSH_COMMAND,
// GIT_EDITOR) stay.
var chatRemovedVars = []string{
	commandDepthVar, commandByVar, "TOPICTREE_COMMAND", "TOPICTREE_COMMAND_FILE",
	commandStoreVar, commandStoreDirVar, storeDirEnv, ownCommitVar, confirmedVar,
	pushCheckedVar, commitCheckedVar, checkLocalCommandsEnv, internalVar, debugVar,
}

const chatRemovedPrefix = "TT_COMMAND_PROPOSAL_"

// chatAssistantVars mark an assistant's shell: the agents agentShell knows,
// read directly, and Codex, whose tool shells carry CODEX_THREAD_ID (checked
// in codex-cli 0.171.0).
var chatAssistantVars = append(append([]string{}, agentVars...), "CODEX_THREAD_ID")

// chatStart is what chat starts: the program's path, its arguments (the
// first as chat.yaml writes it), its folder and its environment.
type chatStart struct {
	dir, program string
	argv, env    []string
}

// cmdChat runs topictree chat. argv0 is the name the program was called by;
// chat chooses no store, and checks its folder against every store of the
// machine, a short command's store among them.
func cmdChat(argv0 string, args []string) int {
	s, err := chatPlan(argv0, args)
	if err != nil {
		return chatFailed(err)
	}
	return startChat(s)
}

// chatFailed prints why chat did not start and gives its exit status.
func chatFailed(err error) int {
	fmt.Fprintln(std.err, "topictree: "+err.Error())
	return 1
}

func chatCannotStart(s chatStart, err error) error {
	return fmt.Errorf("cannot start %s (%v).", s.program, err)
}

// chatPlan works out what chat starts, or why it does not.
func chatPlan(argv0 string, args []string) (chatStart, error) {
	if err := chatRefusal(); err != nil {
		return chatStart{}, err
	}
	path, err := chatConfigPath()
	if err != nil {
		return chatStart{}, err
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return chatStart{}, fmt.Errorf("no %s: create %s with the folder to start in and the program to run, for example:\n%s", chatFile, path, chatExample)
	}
	dir, run, err := readChatConfig(path)
	if err != nil {
		return chatStart{}, err
	}
	if fi, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return chatStart{}, fmt.Errorf("chat's folder %s does not exist. Create it, or change dir in %s.", dir, path)
	} else if err != nil {
		return chatStart{}, fmt.Errorf("cannot open chat's folder %s (%v). Change dir in %s.", dir, err, path)
	} else if !fi.IsDir() {
		return chatStart{}, fmt.Errorf("chat's folder %s is not a folder. Change dir in %s.", dir, path)
	}
	stores, err := chatStores(argv0)
	if err != nil {
		return chatStart{}, err
	}
	if what, refused := chatOverlap(dir, stores); refused {
		return chatStart{}, fmt.Errorf("chat does not start in or around a store folder: %s. Choose another dir in %s.", what, path)
	}
	if strings.HasPrefix(run[0], "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return chatStart{}, fmt.Errorf("chat's program %s starts with ~/, but no home folder is set. Change run in %s.", run[0], path)
		}
		run = append([]string{filepath.Join(home, filepath.FromSlash(run[0][2:]))}, run[1:]...)
	}
	program, err := chatProgram(run[0], dir)
	if err != nil {
		return chatStart{}, fmt.Errorf("%v. Install it, or change run in %s.", err, path)
	}
	argv := append(append([]string{}, run...), args...)
	var env []string
	for _, kv := range chatEnv(os.Environ()) {
		if name, _, _ := strings.Cut(kv, "="); !chatSameName(name, "PWD") {
			env = append(env, kv)
		}
	}
	return chatStart{dir: dir, program: program, argv: argv, env: append(env, "PWD="+dir)}, nil
}

// chatRefusal says why chat cannot start from here: an assistant's shell, a
// user-defined command or a job, where an interactive session has no place.
func chatRefusal() error {
	for _, v := range chatAssistantVars {
		if os.Getenv(v) != "" {
			return fmt.Errorf("chat starts an interactive session for you, so an assistant's shell cannot run it (%s is set). Run it in your own terminal.", v)
		}
	}
	if os.Getenv(commandDepthVar) != "" && commandDepth() > 0 {
		return fmt.Errorf("chat is unavailable inside a user-defined command (%s is set). Run it in your own terminal.", commandDepthVar)
	}
	if os.Getenv("TOPICTREE_JOB") != "" {
		return errors.New("chat is unavailable in a job (TOPICTREE_JOB is set). Run it in your own terminal.")
	}
	return nil
}

// chatConfigPath is chat.yaml's path, beside TopicTree's config file.
func chatConfigPath() (string, error) {
	f := userconf.Path()
	if f == "" {
		return "", fmt.Errorf("the system names no user config folder (HOME, or on Windows %%AppData%%, is not set), so chat has no %s to read", chatFile)
	}
	return filepath.Join(filepath.Dir(f), chatFile), nil
}

// readChatConfig reads chat.yaml strictly: one YAML document, a mapping of
// exactly dir and run; dir absolute or starting with ~/ (returned with ~/
// taken as the home folder), run a non-empty list of non-empty strings.
func readChatConfig(path string) (dir string, run []string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("cannot read %s. Make it readable.", path)
	}
	at := func(n *yaml.Node, format string, a ...any) error {
		if n == nil {
			return fmt.Errorf("%s: %s", path, fmt.Sprintf(format, a...))
		}
		return fmt.Errorf("%s:%d: %s", path, n.Line, fmt.Sprintf(format, a...))
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	var doc yaml.Node
	if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
		return "", nil, at(nil, "%s is empty; it takes dir and run, for example:\n%s", chatFile, chatExample)
	} else if err != nil {
		return "", nil, at(nil, "%v", err)
	}
	var second yaml.Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		if err != nil {
			return "", nil, at(nil, "%v", err)
		}
		return "", nil, at(&second, "%s must be one YAML document", chatFile)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || root.Tag != "!!map" {
		return "", nil, at(root, "%s must be a mapping of dir and run", chatFile)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Kind != yaml.ScalarNode || (k.Value != "dir" && k.Value != "run") {
			return "", nil, at(k, "unknown key %s; %s takes dir and run.", k.Value, chatFile)
		}
		if seen[k.Value] {
			return "", nil, at(k, "%s is given twice", k.Value)
		}
		seen[k.Value] = true
		switch k.Value {
		case "dir":
			if v.Kind != yaml.ScalarNode || v.Tag != "!!str" || v.Value == "" {
				return "", nil, at(v, "dir must be an absolute path or start with ~/")
			}
			switch {
			case strings.HasPrefix(v.Value, "~/"):
				home, err := os.UserHomeDir()
				if err != nil || home == "" {
					return "", nil, at(v, "dir starts with ~/, but no home folder is set")
				}
				dir = filepath.Join(home, filepath.FromSlash(v.Value[2:]))
			case filepath.IsAbs(v.Value):
				dir = filepath.Clean(v.Value)
			default:
				return "", nil, at(v, "dir must be an absolute path or start with ~/")
			}
		case "run":
			bad := v.Kind != yaml.SequenceNode || len(v.Content) == 0
			for _, e := range v.Content {
				if e.Kind != yaml.ScalarNode || e.Tag != "!!str" || e.Value == "" {
					bad = true
				}
			}
			if bad {
				return "", nil, at(v, "run must be a non-empty list of strings: the program and its fixed arguments")
			}
			run = nil
			for _, e := range v.Content {
				run = append(run, e.Value)
			}
		}
	}
	if !seen["dir"] {
		return "", nil, at(nil, "dir is missing; %s takes dir and run.", chatFile)
	}
	if !seen["run"] {
		return "", nil, at(nil, "run is missing; %s takes dir and run.", chatFile)
	}
	return dir, run, nil
}

// chatEnv is the environment chat passes on: env without chatRemovedVars, the
// chatRemovedPrefix names and git's location variables (gitrun.LocationEnv), so the
// session's git finds its repository from its folder.
func chatEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if chatRemoved(name) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func chatRemoved(name string) bool {
	for _, v := range chatRemovedVars {
		if chatSameName(name, v) {
			return true
		}
	}
	for _, v := range gitrun.LocationEnv {
		if chatSameName(name, v) {
			return true
		}
	}
	return len(name) >= len(chatRemovedPrefix) && chatSameName(name[:len(chatRemovedPrefix)], chatRemovedPrefix)
}

// chatSameName compares variable names as the system does: Windows ignores
// case.
func chatSameName(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// chatStores are the store folders chat keeps away from: every folder the
// config file names for a store (both of a store refused for two, a store_dir
// kept beside a different store main), read strictly (a file that cannot be
// read refuses), and the folders the store variables name.
func chatStores(argv0 string) ([]string, error) {
	_ = argv0 // a short command's store is one of the config file's
	var out []string
	if userconf.Path() != "" {
		f, err := userconf.LoadStrict()
		if err != nil {
			return nil, fmt.Errorf("cannot read %s, which chat needs to keep away from this machine's store folders. Make it readable.", userconf.Path())
		}
		out = append(out, f.Folders()...)
	}
	for _, v := range []string{storeDirEnv, commandStoreDirVar} {
		if d := os.Getenv(v); d != "" {
			out = append(out, d)
		}
	}
	return out, nil
}

// chatOverlap says whether dir is a store folder, lies inside one or holds
// one, compared by their real paths, and how.
func chatOverlap(dir string, stores []string) (string, bool) {
	real := chatRealPath(dir)
	for _, s := range stores {
		if s == "" {
			continue
		}
		rs := chatRealPath(s)
		switch {
		case chatSamePath(real, rs):
			return dir + " is the store folder " + s, true
		case chatUnder(real, rs):
			return dir + " lies inside the store folder " + s, true
		case chatUnder(rs, real):
			return dir + " holds the store folder " + s, true
		}
	}
	return "", false
}

func chatRealPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// chatSamePath: the same path, or the same folder by another spelling (a
// file system that ignores case).
func chatSamePath(a, b string) bool {
	if a == b {
		return true
	}
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// chatUnder says whether child lies below parent.
func chatUnder(child, parent string) bool {
	for p := filepath.Dir(child); ; p = filepath.Dir(p) {
		if chatSamePath(p, parent) {
			return true
		}
		if filepath.Dir(p) == p {
			return false
		}
	}
}

// chatSpaceHint is added when a program that is not found holds a blank:
// probably arguments written into the program's item.
const chatSpaceHint = " (write each argument as its own list item: run: [claude, -c])"

// chatProgram finds run[0]: on PATH, or, when it holds a path separator, as
// given, taken against dir when relative.
func chatProgram(name, dir string) (string, error) {
	hint := ""
	if strings.ContainsAny(name, " \t") {
		hint = chatSpaceHint
	}
	if !strings.ContainsAny(name, "/"+string(filepath.Separator)) {
		p, err := exec.LookPath(name)
		if errors.Is(err, exec.ErrDot) {
			return "", fmt.Errorf("chat's program %s is found only through a relative folder on PATH (such as .), which chat does not use; give its path", name)
		}
		if err != nil {
			return "", fmt.Errorf("chat's program %s is not on PATH%s", name, hint)
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return p, nil
	}
	p := filepath.FromSlash(name)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if _, err := os.Stat(p); err != nil && (runtime.GOOS != "windows" || !errors.Is(err, os.ErrNotExist)) {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("chat's program %s does not exist%s", p, hint)
		}
		return "", fmt.Errorf("chat's program %s cannot be read (%v)", p, err)
	}
	found, err := exec.LookPath(p)
	if err != nil {
		if _, serr := os.Stat(p); serr != nil {
			return "", fmt.Errorf("chat's program %s does not exist%s", p, hint)
		}
		return "", fmt.Errorf("chat's program %s is not a program it can run", p)
	}
	return found, nil
}
