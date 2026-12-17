package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	commandDepthVar    = "TOPICTREE_DEPTH"
	commandStoreVar    = "TOPICTREE_STORE"
	commandStoreDirVar = "TOPICTREE_STORE_DIR"
	commandByVar       = "TOPICTREE_BY"
	maxCommandDepth    = 5
)

// splitCommandArgs takes only the store options before the child's arguments.
func splitCommandArgs(args []string) (store string, child []string, err error) {
	store = callStore.name
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return store, args[1:], nil
		}
		var name string
		switch {
		case arg == storeOpt:
			if len(args) < 2 {
				return "", nil, errors.New("--store needs a store's name")
			}
			name, args = args[1], args[2:]
		case strings.HasPrefix(arg, storeOpt+"="):
			name, args = strings.TrimPrefix(arg, storeOpt+"="), args[1:]
		default:
			return store, args, nil
		}
		switch name {
		case "", "--", storeOpt:
			return "", nil, errors.New("--store needs a store's name")
		case "all":
			return "", nil, errors.New("--store all is unavailable for user-defined commands")
		}
		if store != "" && store != name {
			return "", nil, fmt.Errorf("stores %q and %q conflict. A user-defined command runs in only one store", store, name)
		}
		store = name
	}
	return store, args, nil
}

func commandDepth() int {
	v := os.Getenv(commandDepthVar)
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return maxCommandDepth
	}
	return n
}

func runByAgent() bool {
	return agentShell() || os.Getenv("TOPICTREE_JOB") != "" || os.Getenv(commandByVar) != ""
}

func commandProvenance() string {
	if by := os.Getenv(commandByVar); by != "" {
		return by
	}
	if job := os.Getenv("TOPICTREE_JOB"); job != "" {
		return "job:" + job
	}
	if agentShell() {
		return "agent"
	}
	return ""
}

type launch struct {
	Source, File, Program string
	Argv                  []string
	Dir                   string
	Env                   []string // entry overrides, sorted
	PathUsed              string
	StoreDir, Store, Word string
	NullStdin             bool
}

func (l launch) describe() string {
	return l.describeWithPath(strconv.QuoteToASCII(l.PathUsed))
}

func (l launch) describeWithPath(pathText string) string {
	var b strings.Builder
	file := l.File
	if l.Source == "repository" {
		file, _ = filepath.Rel(l.StoreDir, l.File)
	}
	cwd, _ := filepath.Rel(l.StoreDir, l.Dir)
	stdin := "inherited"
	if l.NullStdin {
		stdin = "null"
	}
	fmt.Fprintf(&b, "store %s %s\ncommand %s from %s %s\nprogram %s\nargv",
		strconv.QuoteToASCII(l.Store), strconv.QuoteToASCII(l.StoreDir), strconv.QuoteToASCII(l.Word),
		strconv.QuoteToASCII(l.Source), strconv.QuoteToASCII(file), strconv.QuoteToASCII(l.Program))
	for _, arg := range l.Argv {
		b.WriteByte(' ')
		b.WriteString(strconv.QuoteToASCII(arg))
	}
	fmt.Fprintf(&b, "\ncwd %s, stdin %s\nPATH %s", strconv.QuoteToASCII(cwd), stdin, pathText)
	if len(l.Env) != 0 {
		b.WriteString("\nenv")
		for _, env := range l.Env {
			b.WriteByte(' ')
			b.WriteString(strconv.QuoteToASCII(env))
		}
	}
	return b.String()
}

type commandLaunchError struct{ error }

func (e commandLaunchError) Unwrap() error { return e.error }

func launchErrorCode(err error) int {
	var failure commandLaunchError
	if errors.As(err, &failure) {
		return 127
	}
	return 1
}

func buildLaunch(c *userCommand, child []string, storeDir string) (launch, error) {
	return buildLaunchWithPath(c, child, storeDir, os.Getenv("PATH"))
}

// buildLaunchWithPath builds the launch as if PATH were path. Confirming a
// proposal passes the proposal's PATH, so a job's or an assistant's proposal
// can be confirmed from a shell with another PATH.
func buildLaunchWithPath(c *userCommand, child []string, storeDir, path string) (launch, error) {
	l := launch{Source: c.Source, File: c.File, PathUsed: path, StoreDir: storeDir, Word: c.Word}
	if c.Source == "repository" {
		l.File = filepath.Join(storeDir, filepath.FromSlash(c.File))
	}
	if len(c.OS) != 0 && !slices.Contains(c.OS, runtime.GOOS) {
		return l, fmt.Errorf("the command is not offered on %s", runtime.GOOS)
	}
	cwd := c.Cwd
	if cwd == "" {
		cwd = "."
	}
	if err := checkLaunchPath(storeDir, cwd, true); err != nil {
		return l, fmt.Errorf("cwd %q: %w", cwd, err)
	}
	l.Dir = filepath.Join(storeDir, cwd)
	pathOverridden := false
	for key, value := range c.Env {
		l.Env = append(l.Env, key+"="+value)
		if commandEnvKey(key) == "PATH" {
			l.PathUsed, pathOverridden = value, true
		}
	}
	slices.Sort(l.Env)
	l.Argv = slices.Concat(c.Run, child)
	if c.Sh != "" {
		l.Argv = slices.Concat([]string{"sh", "-c", c.Sh, c.Word}, child)
	}
	program := l.Argv[0]
	if relativeProgram(program) {
		base := l.programBase(storeDir)
		if err := checkRelativeProgram(base, program); err != nil {
			return l, err
		}
		l.Program = filepath.Join(base, program)
		return l, nil
	}
	var err error
	if filepath.IsAbs(program) {
		l.Program, err = exec.LookPath(program)
	} else {
		l.Program, err = lookUpCommandProgram(program, storeDir, l.PathUsed, pathOverridden)
	}
	if err != nil {
		return l, commandLaunchError{err}
	}
	return l, nil
}

func (l launch) programBase(storeDir string) string {
	if l.Source == "local" {
		return filepath.Dir(l.File)
	}
	return storeDir
}

func relativeProgram(program string) bool {
	return !filepath.IsAbs(program) && (strings.ContainsRune(program, '/') ||
		strings.ContainsRune(program, filepath.Separator) || filepath.VolumeName(program) != "")
}

func checkRelativeProgram(base, program string) error {
	err := checkLaunchPath(base, program, false)
	if err == nil {
		return nil
	}
	problem := fmt.Errorf("run program %q: %w", program, err)
	if errors.Is(err, os.ErrNotExist) {
		return commandLaunchError{problem}
	}
	return problem
}

func checkLaunchPath(base, path string, folder bool) error {
	if !filepath.IsLocal(path) {
		return errors.New("the path must stay inside its base folder")
	}
	if _, err := commandPathInfo(base, ".", true); err != nil {
		return err
	}
	_, err := commandPathInfo(base, filepath.ToSlash(path), folder)
	return err
}

// Search from the store root in both the initial call and confirmation.
func lookUpCommandProgram(program, storeDir, path string, pathOverridden bool) (_ string, err error) {
	previous, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if previous != storeDir {
		if err := os.Chdir(storeDir); err != nil {
			return "", err
		}
		defer func() {
			if restoreErr := os.Chdir(previous); err == nil {
				err = restoreErr
			}
		}()
	}
	// A confirmation passes the proposal's PATH. lookOnCommandPath skips the
	// Windows search of the current folder, which the proposal refused anyway.
	if pathOverridden || path != os.Getenv("PATH") {
		return lookOnCommandPath(program, path)
	}
	resolved, err := exec.LookPath(program)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

// Like exec.LookPath, refuse a program found through a relative PATH entry.
// Use LookPath on each candidate so platform executable rules still apply.
func lookOnCommandPath(program, path string) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		candidate, err := filepath.Abs(filepath.Join(dir, program))
		if err != nil {
			return "", err
		}
		if resolved, err := exec.LookPath(candidate); err == nil {
			if !filepath.IsAbs(dir) {
				return "", &exec.Error{Name: program, Err: exec.ErrDot}
			}
			return resolved, nil
		}
	}
	return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
}

func checkAgentProgram(l launch, files map[string]string) error {
	for _, path := range slices.Sorted(maps.Keys(files)) {
		what := commandFileLabel(l, path)
		if err := checkLaunchPath(l.StoreDir, filepath.FromSlash(path), false); err != nil {
			return fmt.Errorf("cannot check %s: %w", what, err)
		}
		status, err := commandsGit("-C", l.StoreDir, "--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "status", "--porcelain", "--untracked-files=all", "--", path)
		if err != nil {
			return fmt.Errorf("cannot check %s: %w", what, err)
		}
		// Status can hide edits to paths with certain index flags. Compare
		// the disk bytes with the committed blob even when status is clean.
		if status == "" {
			blob, err := commandsGit("-C", l.StoreDir, "hash-object", "--no-filters", "--", path)
			if err != nil {
				return fmt.Errorf("cannot check %s: %w", what, err)
			}
			if strings.TrimSpace(blob) == files[path] {
				continue
			}
		}
		return fmt.Errorf("%s differs from HEAD. Use the committed script or check in the edit", what)
	}
	return nil
}

func commandEnvKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func childEnv(l launch, depth int, by, session string) []string {
	overrides := append(slices.Clone(l.Env),
		commandStoreVar+"="+l.Store, commandStoreDirVar+"="+l.StoreDir,
		"TOPICTREE_COMMAND="+l.Word, "TOPICTREE_COMMAND_FILE="+l.File,
		commandDepthVar+"="+strconv.Itoa(depth), commandByVar+"="+by)
	// a command's child is a call of the user's own: it logs its own usage line
	skip := map[string]bool{ownCommitVar: true, confirmedVar: true, pushCheckedVar: true, commitCheckedVar: true, internalVar: true}
	if l.NullStdin {
		// Use the proposal's provenance, including for nested writes and hooks.
		for _, v := range agentVars {
			skip[v] = true
		}
		skip[claudeSessionVar] = true
		if session != "" {
			overrides = append(overrides, claudeSessionVar+"="+session)
		}
		skip["TOPICTREE_JOB"] = true
		if job, ok := strings.CutPrefix(by, "job:"); ok {
			overrides = append(overrides, "TOPICTREE_JOB="+job)
		}
		// Run with the PATH the proposal recorded, unless the entry sets one.
		if !slices.ContainsFunc(l.Env, func(e string) bool {
			key, _, _ := strings.Cut(e, "=")
			return commandEnvKey(key) == "PATH"
		}) {
			skip[commandEnvKey("PATH")] = true
			if l.PathUsed != "" {
				overrides = append(overrides, "PATH="+l.PathUsed)
			}
		}
	}
	for _, entry := range overrides {
		key, _, _ := strings.Cut(entry, "=")
		skip[commandEnvKey(key)] = true
	}
	var env []string
	for _, entry := range (&exec.Cmd{Dir: l.Dir}).Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !skip[commandEnvKey(key)] {
			env = append(env, entry)
		}
	}
	return append(env, overrides...)
}

func startLaunch(l launch, depth int, by, session string) (int, error) {
	cmd := exec.Command(l.Program)
	cmd.Args, cmd.Dir, cmd.Env = l.Argv, l.Dir, childEnv(l, depth, by, session)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if !l.NullStdin {
		cmd.Stdin = os.Stdin // nil connects the child to the null device
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	if program := l.Argv[0]; relativeProgram(program) {
		if err := checkRelativeProgram(l.programBase(l.StoreDir), program); err != nil {
			return launchErrorCode(err), err
		}
	}
	cwd, err := filepath.Rel(l.StoreDir, l.Dir)
	if err != nil {
		return 1, err
	}
	if err := checkLaunchPath(l.StoreDir, cwd, true); err != nil {
		return 1, fmt.Errorf("cwd %q: %w", cwd, err)
	}
	if err := cmd.Start(); err != nil {
		return 127, err
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case sig := <-signals:
				_ = cmd.Process.Signal(sig)
			case <-done:
				return
			}
		}
	}()
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return 127, err
		}
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	return 0, nil
}

func loadStoreCommands(dir string, agent bool) (_ commandSet, err error) {
	previous, err := os.Getwd()
	if err != nil {
		return commandSet{}, err
	}
	if err := os.Chdir(dir); err != nil {
		return commandSet{}, err
	}
	defer func() { err = os.Chdir(previous) }()
	return loadCommands(agent), nil
}

func runUserCommand(word string, args []string) int {
	report := func(code int, format string, a ...any) int {
		fmt.Fprintf(std.err, "topictree: %s\n", fmt.Sprintf(format, a...))
		return code
	}
	unknown := func() int { return report(1, "unknown command '%s'; see topictree help", word) }
	if !reCmdWord.MatchString(word) || reservedCommandWord(word) {
		return unknown()
	}
	name, child, err := splitCommandArgs(args)
	if err != nil {
		return report(1, "%v", err)
	}
	if name != "" {
		callStore.name, callStore.given = name, true
	}
	store := chooseStore()
	if store.err != "" {
		return report(1, "%s", store.err)
	}
	if store.dir == "" {
		return unknown()
	}
	if !filepath.IsAbs(store.dir) {
		return report(1, "%s must be an absolute path (got %q)", store.from, store.dir)
	}
	store.dir = filepath.Clean(store.dir)
	agent := runByAgent()
	set, err := loadStoreCommands(store.dir, agent)
	if err != nil {
		return report(1, "cannot read commands in %q: %v", store.dir, err)
	}
	if why := set.Refused[word]; why != "" {
		return report(1, "%s: %s", word, why)
	}
	c := set.Cmds[word]
	if c == nil {
		if set.localRefusal != "" {
			return report(1, "%s: %s", word, set.localRefusal)
		}
		return unknown()
	}
	facts.cmd = word // a word the store defines, not a value
	if commandDepth() >= maxCommandDepth {
		return report(1, "%s: user-defined command nesting limit (%d) reached", word, maxCommandDepth)
	}
	l, err := buildLaunch(c, child, store.dir)
	if err != nil {
		code := launchErrorCode(err)
		if code == 127 {
			return report(code, "%s: cannot launch: %v", word, err)
		}
		return report(code, "%s: %v", word, err)
	}
	l.Store = store.name
	if agent && (c.Source == "repository" || c.Ask) {
		version, err := versionOf(c, l)
		if err != nil {
			return report(1, "%s: %v", word, err)
		}
		if err := checkAgentProgram(l, version.Files); err != nil {
			return report(1, "%s: %v", word, err)
		}
		// confirm_commands = off in the store's section skips this check;
		// ask: true below still asks.
		if confirmOn, _ := confirmFor(store); c.Source == "repository" && confirmOn && !confirmedHas(store.dir, word, version) {
			reason := "unconfirmed"
			if confirmedAny(store.dir, word) {
				reason = "changed"
			}
			proposeCommand(c, l, child, version, reason)
			return 1
		}
		if c.Ask {
			proposeCommand(c, l, child, version, "ask")
			return 1
		}
	}
	code, err := startLaunch(l, commandDepth()+1, commandProvenance(), "")
	if err != nil {
		if code == 127 {
			return report(code, "%s: cannot launch: %v", word, err)
		}
		return report(code, "%s: %v", word, err)
	}
	facts.userExit = true
	return code
}
