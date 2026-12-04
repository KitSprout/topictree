package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// netTimeout bounds every git command that talks to the remote.
func netTimeout() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("TT_NET_SECS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 60 * time.Second
}

// gitCmd runs git in the current folder. timeout 0 means none.
func gitCmd(timeout time.Duration, stdin []byte, args ...string) (stdout, stderr string, err error) {
	return gitCmdEnv(timeout, stdin, nil, args...)
}

// gitCmdEnv is gitCmd with variables added to git's environment: TopicTree's
// identity on the commits it makes, a temporary index.
func gitCmdEnv(timeout time.Duration, stdin []byte, env []string, args ...string) (stdout, stderr string, err error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if len(wtArgs) > 0 && (len(args) == 0 || args[0] != "-C") {
		args = append(append([]string{}, wtArgs...), args...) // in a worktree, through its git folder
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "LANGUAGE=C"), env...)
	cmd.WaitDelay = 5 * time.Second
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s", timeout)
	}
	return o.String(), e.String(), err
}

// git runs a local git command and returns its output without the final newline.
func git(args ...string) (string, error) {
	out, errOut, err := gitCmd(0, nil, args...)
	if err != nil {
		return strings.TrimRight(out, "\n"), fmt.Errorf("git %s: %s", args[0], firstLine(errOut, err))
	}
	return strings.TrimRight(out, "\n"), nil
}

// gitNet runs a git command that talks to the remote, with the time limit.
func gitNet(args ...string) (string, error) { return gitNetEnv(nil, args...) }

// gitNetEnv is gitNet with variables added to git's environment.
func gitNetEnv(env []string, args ...string) (string, error) {
	out, errOut, err := gitCmdEnv(netTimeout(), nil, env, args...)
	if err != nil {
		return out, fmt.Errorf("%s", firstLine(errOut, err))
	}
	return out, nil
}

func gitOK(args ...string) bool {
	_, _, err := gitCmd(0, nil, args...)
	return err == nil
}

// gitVersion is the version of the git on the PATH, as major and minor.
func gitVersion() (major, minor int, text string) {
	out, err := git("version")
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

// gitAtLeast says whether the git on the PATH is this version or later.
func gitAtLeast(major, minor int) bool {
	a, b, _ := gitVersion()
	return a > major || a == major && b >= minor
}

// firstLine gives the first meaningful line of git's error output.
func firstLine(errOut string, err error) string {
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

// allLines joins git's error output into one line, cut to n bytes at most,
// never inside a character.
func allLines(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + "..."
	}
	return s
}

// refusalRoom is how much of a hook's refusal a command repeats: room for a
// format problem's sentence with its fix.
const refusalRoom = 900

// dropRepoEnv drops the git settings in the environment that would point
// topictree's git at another repository, index, configuration or program
// (an SSH command among them, which would win over the folder's key). The
// hooks keep them: git sets them for the hooks it runs.
func dropRepoEnv() {
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_CONFIG",
		"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_EXEC_PATH",
		"GIT_TEMPLATE_DIR", "GIT_EXTERNAL_DIFF", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_PAGER",
		"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_ASKPASS", "GIT_PROXY_COMMAND"} {
		_ = os.Unsetenv(k)
	}
}

// dropPathspecEnv drops the settings that change how git reads the paths
// topictree names (as globs, ignoring case), in every command, the hooks'
// checks included: git never sets them for a hook.
func dropPathspecEnv() {
	for _, k := range []string{"GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS", "GIT_LITERAL_PATHSPECS"} {
		_ = os.Unsetenv(k)
	}
}
