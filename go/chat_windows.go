//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// startChat runs the program as a child on this console, in its folder, and
// exits with its code. Ctrl-C goes to the program: TopicTree ignores it while
// it waits.
func startChat(s chatStart) int {
	cmd := &exec.Cmd{Path: s.program, Args: s.argv, Dir: s.dir, Env: s.env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	// Ctrl-C reaches every process on the console. signal.Ignore does not
	// stop it ending TopicTree on Windows (the runtime handles the console
	// event only for a signal someone is notified of), and
	// SetConsoleCtrlHandler(NULL, TRUE) would be inherited by the program.
	// So TopicTree asks to be notified and never reads the channel: the
	// event is taken, and TopicTree waits for the program to end.
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	defer signal.Stop(ch)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		return chatFailed(chatCannotStart(s, err))
	}
	return 0
}
