// Package calllog keeps TopicTree's own line files: a private file of
// capped lines with one rotation, and a file the user named that is never
// rotated. A line is appended with one write and read back line by line;
// a line that cannot be read whole is skipped and counted.
package calllog

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"topictree/internal/filelock"
)

const (
	// Cap is the size at which a file is full: a default file at or over it
	// is rotated before the next line, a named file takes no more lines.
	Cap = 1 << 20
	// MaxLine is the longest line in bytes, without its newline: a longer
	// line is cut when written and skipped when read.
	MaxLine = 16 << 10
	// NamedHeader is the first line of a named file TopicTree created.
	NamedHeader = "# topictree debug log"
)

var (
	// ErrFull is the error of a named file at or over Cap.
	ErrFull = errors.New("the file is full")
	// ErrNotOurs is the error of a named path that is not a file TopicTree
	// created: a link, not a plain file, or a file without NamedHeader.
	ErrNotOurs = errors.New("not a file TopicTree created")
)

// errNotPlain is the error of a path that is a link or not a plain file.
var errNotPlain = errors.New("not a plain file (a link or a folder)")

// rename is os.Rename; a variable so that a test can make it fail.
var rename = os.Rename

// ellipsis ends a line that was cut.
const ellipsis = "…"

// cut shortens a line to MaxLine bytes, its end replaced by an ellipsis,
// without splitting a character of several bytes.
func cut(line []byte) []byte {
	if len(line) <= MaxLine {
		return line
	}
	keep := MaxLine - len(ellipsis)
	for keep > 0 && !utf8.RuneStart(line[keep]) {
		keep--
	}
	out := make([]byte, 0, keep+len(ellipsis))
	return append(append(out, line[:keep]...), ellipsis...)
}

// record is a line as written: cut, with its newline.
func record(line []byte) []byte {
	line = cut(line)
	out := make([]byte, 0, len(line)+1)
	return append(append(out, line...), '\n')
}

// plain refuses a path that exists and is not a plain file; a missing path
// is accepted.
func plain(path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is %w", path, errNotPlain)
	}
	return nil
}

// open opens a path for appending without following a link at it, and
// makes sure that what it opened is a plain file. The opened file is not
// compared with the path again: another writer may have rotated it since,
// and a line written to the rotated file is kept there.
func open(path string, flag int) (*os.File, error) {
	f, err := openNoFollow(path, flag)
	if err != nil {
		return nil, err
	}
	if held, err := f.Stat(); err != nil || !held.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is %w", path, errNotPlain)
	}
	return f, nil
}

// write writes b with one write and closes f.
func write(f *os.File, b []byte) error {
	_, err := f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Append adds a line to a file in TopicTree's own folder. The folder is made
// 0700 when missing and refused when it is a link; the file is made 0600
// and refused when it is a link or not a plain file; an existing file's mode
// is kept. A file at or over Cap is first renamed to <file>.1, replacing
// it, under a lock beside it taken without waiting: when the lock is busy
// or the rename fails, the line is appended without a rotation and a later
// call rotates. A line longer than MaxLine is cut; it must hold no newline.
func Append(file string, line []byte) error {
	dir := filepath.Dir(file)
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder (a link or a file)", dir)
	}
	if err := plain(file); err != nil {
		return err
	}
	rotate(file)
	f, err := open(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return err
	}
	return write(f, record(line))
}

// rotate renames a file at or over Cap to <file>.1 when it can take the
// lock beside it at once; a busy lock or a failed rename leaves the file.
func rotate(file string) {
	unlock, err := filelock.BesideWait(file+".lock", 0)
	if err != nil {
		return
	}
	defer unlock()
	if fi, err := os.Lstat(file); err == nil && fi.Mode().IsRegular() && fi.Size() >= Cap {
		_ = rename(file, file+".1")
	}
}

// AppendNamed adds a line to a file the user named. No folder is made and
// the file is never rotated. A new file starts with NamedHeader. An existing
// one is taken only when it is a plain file whose first line is NamedHeader
// (ErrNotOurs otherwise) and is under Cap (ErrFull otherwise); it is left
// unchanged when refused. A line longer than MaxLine is cut; it must hold no
// newline.
func AppendNamed(file string, line []byte) error {
	if err := plain(file); err != nil {
		return notOurs(err)
	}
	f, err := openNoFollow(file, os.O_APPEND|os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	if err == nil {
		return write(f, append([]byte(NamedHeader+"\n"), record(line)...))
	}
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	f, err = open(file, os.O_APPEND|os.O_RDWR)
	if err != nil {
		return notOurs(err)
	}
	head := make([]byte, len(NamedHeader)+2)
	n, rerr := f.ReadAt(head, 0)
	if rerr != nil && rerr != io.EOF {
		f.Close()
		return rerr
	}
	first, _, _ := bytes.Cut(head[:n], []byte("\n"))
	if len(first) == n || string(bytes.TrimSuffix(first, []byte("\r"))) != NamedHeader {
		f.Close()
		return fmt.Errorf("%s does not start with %q: %w", file, NamedHeader, ErrNotOurs)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if fi.Size() >= Cap {
		f.Close()
		return fmt.Errorf("%s: %w", file, ErrFull)
	}
	return write(f, record(line))
}

// notOurs marks a path refused as a link or not a plain file with
// ErrNotOurs; other errors are returned as they are.
func notOurs(err error) error {
	if errors.Is(err, errNotPlain) {
		return fmt.Errorf("%w: %w", err, ErrNotOurs)
	}
	return err
}

// Lines passes each line of <file>.1 and then of file to fn, without its
// newline; the slice is valid only during the call. A final line without a
// newline is a line; empty lines are left out. A missing file is no error.
// A line over MaxLine is not passed and is counted in skipped, and reading
// goes on after it. A path that is a link or not a plain file is an error
// and is not read.
func Lines(file string, fn func(line []byte)) (skipped int, err error) {
	for _, p := range []string{file + ".1", file} {
		n, err := linesOf(p, fn)
		skipped += n
		if err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}

func linesOf(path string, fn func(line []byte)) (skipped int, err error) {
	f, err := openRead(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return 0, fmt.Errorf("%s is %w", path, errNotPlain)
	}
	r := bufio.NewReaderSize(f, 64<<10)
	line := make([]byte, 0, MaxLine)
	over := false
	for {
		chunk, err := r.ReadSlice('\n')
		ended := err == nil
		if ended {
			chunk = chunk[:len(chunk)-1]
		}
		if !over {
			if len(line)+len(chunk) > MaxLine {
				over, line = true, line[:0]
			} else {
				line = append(line, chunk...)
			}
		}
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return skipped, err
		}
		if ended || err == io.EOF {
			if over {
				skipped++
			} else if len(line) > 0 {
				fn(line)
			}
			over, line = false, line[:0]
		}
		if err == io.EOF {
			return skipped, nil
		}
	}
}

// Clear removes each file, its <file>.1 and its <file>.lock, and names
// those it removed. Missing files are not errors; a folder at one of the
// paths is not removed and is an error.
func Clear(files ...string) (removed []string, err error) {
	var errs []error
	for _, f := range files {
		for _, p := range []string{f, f + ".1", f + ".lock"} {
			fi, lerr := os.Lstat(p)
			if errors.Is(lerr, os.ErrNotExist) {
				continue
			}
			if lerr == nil && fi.IsDir() {
				lerr = fmt.Errorf("%s is a folder", p)
			}
			if lerr == nil {
				lerr = os.Remove(p)
			}
			if lerr != nil {
				errs = append(errs, lerr)
				continue
			}
			removed = append(removed, p)
		}
	}
	return removed, errors.Join(errs...)
}
