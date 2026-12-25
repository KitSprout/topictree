// Package gitrun runs git for TopicTree: in the C locale, never prompting,
// with a time limit when asked. It holds no state of a call: the caller passes
// the arguments that point git at a worktree's git folder.
package gitrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// NetTimeout bounds every git command that talks to the remote.
func NetTimeout() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("TT_NET_SECS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 60 * time.Second
}

// Observe, when set, is told of every git process Run started: its
// arguments, how long it ran, its exit status (-1 when it did not start or
// was stopped) and what it printed on standard error. It is nil unless the
// caller keeps a log.
var Observe func(args []string, d time.Duration, exit int, stderr string)

// Run runs git in the current folder, with prefix before args unless args
// start with -C (in a worktree, through its git folder) and env added to git's
// environment (TopicTree's identity on the commits it makes, a temporary
// index). Every call runs with core.fsmonitor off and untracked files shown.
// timeout 0 means none.
func Run(prefix []string, timeout time.Duration, stdin []byte, env []string, args ...string) (stdout, stderr string, err error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if len(prefix) > 0 && (len(args) == 0 || args[0] != "-C") {
		args = append(append([]string{}, prefix...), args...)
	}
	// -c comes before -C; no program of core.fsmonitor runs in any call, and a
	// user's status.showUntrackedFiles=no does not hide a file from a status or from
	// git's own check in worktree remove. A call that names --untracked-files keeps
	// its own. The setting goes by -c, not by GIT_CONFIG_COUNT, which would replace
	// the settings a caller gives git that way.
	args = append([]string{"-c", "core.fsmonitor=false", "-c", "status.showUntrackedFiles=normal"}, args...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "LANGUAGE=C"), env...)
	cmd.WaitDelay = 5 * time.Second
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	start := time.Now()
	err = cmd.Run()
	if Observe != nil {
		exit := 0
		if err != nil {
			exit = -1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitCode()
			}
		}
		Observe(args, time.Since(start), exit, e.String())
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s", timeout)
	}
	return o.String(), e.String(), err
}

// Version is the version of the git on the PATH, as major and minor.
func Version() (major, minor int, text string) {
	out, _, err := Run(nil, 0, nil, nil, "version")
	out = strings.TrimRight(out, "\n")
	if err != nil {
		return 0, 0, "unknown"
	}
	f := strings.Fields(out) // git version 2.56.0 (…)
	if len(f) < 3 {
		return 0, 0, out
	}
	p := strings.SplitN(f[2], ".", 3)
	if len(p) >= 2 {
		major, _ = strconv.Atoi(p[0])
		minor, _ = strconv.Atoi(p[1])
	}
	return major, minor, f[2]
}

// AtLeast says whether the git on the PATH is this version or later.
func AtLeast(major, minor int) bool {
	a, b, _ := Version()
	return a > major || a == major && b >= minor
}

// FirstLine gives the first meaningful line of git's error output.
func FirstLine(errOut string, err error) string {
	for _, l := range strings.Split(errOut, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "hint:") {
			return l
		}
	}
	if err != nil {
		return err.Error()
	}
	return "unknown error"
}

// AllLines joins git's error output into one line, cut to n bytes at most,
// never inside a character.
func AllLines(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + "..."
	}
	return s
}

// RepoEnv are the git settings in the environment that would point
// TopicTree's git at another repository, index, configuration or program (an
// SSH command among them, which would win over the folder's key). The hooks
// keep them: git sets them for the hooks it runs.
var RepoEnv = append(append([]string{}, LocationEnv...), "GIT_CONFIG",
	"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_EXEC_PATH",
	"GIT_TEMPLATE_DIR", "GIT_EXTERNAL_DIFF", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_PAGER",
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_ASKPASS", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE", "GIT_PROXY_COMMAND")

// PathspecEnv are the settings that change how git reads the paths TopicTree
// names (as globs, ignoring case), dropped in every command, the hooks'
// checks included: git never sets them for a hook.
var PathspecEnv = []string{"GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS", "GIT_LITERAL_PATHSPECS"}

// LocationEnv are the settings that point git at another repository or index; a call that
// reads the caller's environment on purpose (the author a commit would carry)
// still drops them.
var LocationEnv = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_PREFIX"}

// UnsafeEnv are settings that weaken git's checks of the remote or write
// what git does to a place the caller names (GIT_ALLOW_PROTOCOL is filtered,
// not dropped). UnsetUnsafe drops them, and every
// GIT_TRACE* variable (they write what git does, headers and credentials
// included, to a file the caller names).
var UnsafeEnv = []string{"GIT_SSL_NO_VERIFY", "GIT_CURL_VERBOSE",
	"GIT_REDIRECT_STDIN", "GIT_REDIRECT_STDOUT", "GIT_REDIRECT_STDERR"}

// nameEqual says whether two environment variable names are the same: names
// are case-insensitive on Windows, case-sensitive elsewhere.
func nameEqual(goos, a, b string) bool {
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// namePrefix says whether the variable name k starts with prefix, by the same rule.
func namePrefix(goos, k, prefix string) bool {
	if goos == "windows" {
		return len(k) >= len(prefix) && strings.EqualFold(k[:len(prefix)], prefix)
	}
	return strings.HasPrefix(k, prefix)
}

// SameName says whether two environment variable names are the same on this
// system.
func SameName(a, b string) bool { return nameEqual(runtime.GOOS, a, b) }

// UnsetUnsafe removes UnsafeEnv and every variable named GIT_TRACE* from this
// process's environment, and takes ext out of GIT_ALLOW_PROTOCOL (a list the
// caller set to restrict git stays; one left empty allows nothing).
func UnsetUnsafe() {
	Unset(UnsafeEnv)
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if !nameEqual(runtime.GOOS, k, "GIT_ALLOW_PROTOCOL") {
			continue
		}
		var keep []string
		for _, p := range strings.Split(v, ":") {
			if !strings.EqualFold(p, "ext") {
				keep = append(keep, p)
			}
		}
		_ = os.Setenv(k, strings.Join(keep, ":"))
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if namePrefix(runtime.GOOS, k, "GIT_TRACE") {
			_ = os.Unsetenv(k)
		}
	}
}

// Unset removes the named variables from this process's environment, whatever
// the case of their names on Windows.
func Unset(names []string) {
	for _, n := range names {
		_ = os.Unsetenv(n)
	}
	if runtime.GOOS != "windows" {
		return
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		for _, n := range names {
			if nameEqual(runtime.GOOS, k, n) {
				_ = os.Unsetenv(k)
			}
		}
	}
}
