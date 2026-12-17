package main

import (
	"io"
	"os"
)

// output is where a call's text goes: out its own output, err refusals and
// warnings, say where say prints (out, or err while out holds a document a
// program reads, or io.Discard in a proposal's dry rebuild). Every write goes
// through std, so what wraps it (the logs, a terminal's emphasis) attaches in
// one place; a test (TestWritesGoThroughStd) keeps it so.
type output struct{ out, err, say io.Writer }

var std = output{out: os.Stdout, err: os.Stderr, say: os.Stdout}

// sayInto sends say to w until restore is called.
func (o *output) sayInto(w io.Writer) (restore func()) {
	was := o.say
	o.say = w
	return func() { o.say = was }
}
