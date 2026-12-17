package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"topictree/internal/gitrun"
)

// gitCmd runs git in the current folder. timeout 0 means none.
func gitCmd(timeout time.Duration, stdin []byte, args ...string) (stdout, stderr string, err error) {
	return gitCmdEnv(timeout, stdin, nil, args...)
}

// gitCmdEnv is gitCmd with variables added to git's environment: TopicTree's
// identity on the commits it makes, a temporary index. In a worktree it runs
// through the worktree's git folder (wtArgs). Every git it runs carries
// internalVar: a hook that git starts for it (the commit's, git hook run's,
// the push's) is part of this call and writes no usage line of its own.
func gitCmdEnv(timeout time.Duration, stdin []byte, env []string, args ...string) (stdout, stderr string, err error) {
	return gitrun.Run(wtArgs, timeout, stdin, internalEnv(env), args...)
}

// git runs a local git command and returns its output without the final newline.
func git(args ...string) (string, error) {
	out, errOut, err := gitCmd(0, nil, args...)
	if err != nil {
		return strings.TrimRight(out, "\n"), fmt.Errorf("git %s: %s", args[0], gitrun.FirstLine(errOut, err))
	}
	return strings.TrimRight(out, "\n"), nil
}

// gitExited checks an exit code where a Git query uses one for an absent value.
func gitExited(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

// gitNet runs a git command that talks to the remote, with the time limit.
func gitNet(args ...string) (string, error) { return gitNetEnv(nil, args...) }

// gitNetEnv is gitNet with variables added to git's environment.
func gitNetEnv(env []string, args ...string) (string, error) {
	out, errOut, err := gitCmdEnv(gitrun.NetTimeout(), nil, env, args...)
	if err != nil {
		return out, fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
	}
	return out, nil
}

func gitOK(args ...string) bool {
	_, _, err := gitCmd(0, nil, args...)
	return err == nil
}

// refusalRoom is how much of a hook's refusal a command repeats: room for a
// format problem's sentence with its fix.
const refusalRoom = 900
