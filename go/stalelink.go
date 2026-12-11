package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// binaryMarker is a text every release of topictree since 0.10 holds, which
// names a file in a link folder as a topictree binary.
const binaryMarker = "topictree init does not take %s; usage:"

// maxBinarySize is the largest file read for the marker.
const maxBinarySize = 64 << 20

// isTopicTreeBinary says whether a path is a regular file (not a link) that
// holds topictree's marker text: a topictree of some version.
func isTopicTreeBinary(path string) bool {
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	// The opened file is the one measured and read: a file replaced or grown
	// since the check above is still held to the limit.
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxBinarySize {
		return false // not a file, or far larger than any release; not read
	}
	return markerWithin(f, maxBinarySize)
}

// markerWithin says whether r holds the marker within its first limit bytes
// and is no longer than that.
func markerWithin(r io.Reader, limit int64) bool {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	return err == nil && int64(len(b)) <= limit && bytes.Contains(b, []byte(binaryMarker))
}

// asideNames are the names a replaced file is put aside under: f.old, then
// f.old-2 and on.
func asideNames(f string) []string {
	out := []string{f + ".old"}
	for i := 2; i <= 20; i++ {
		out = append(out, fmt.Sprintf("%s.old-%d", f, i))
	}
	return out
}

// removeOldAsides removes what an earlier renewal left beside f: a file under
// an aside name that is a topictree binary (a file of the user's is never
// touched). It says whether one is left, which Windows holds open.
func removeOldAsides(f string) (left bool) {
	for _, a := range asideNames(f) {
		if isTopicTreeBinary(a) && os.Remove(a) != nil {
			left = true
		}
	}
	return left
}

// renewStaleLink replaces the file f (a hard link left on an older topictree)
// with a hard link to self: f moves aside under a free name (f.old, or the
// next when the user has a file of that name), the link is made, and the old
// file is removed (left for a later run when Windows holds it open). When the
// link cannot be made, f is put back.
func renewStaleLink(f, self string) error {
	aside := ""
	for _, a := range asideNames(f) {
		_, err := os.Lstat(a)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && isTopicTreeBinary(a) && os.Remove(a) == nil) {
			aside = a
			break
		}
	}
	if aside == "" {
		return fmt.Errorf("every name %s.old… is taken", f)
	}
	if err := os.Rename(f, aside); err != nil {
		return err
	}
	if err := os.Link(self, f); err != nil {
		if rerr := os.Rename(aside, f); rerr != nil {
			return fmt.Errorf("%v; and %s could not be put back (%v): it is at %s", err, f, rerr, aside)
		}
		return err
	}
	_ = os.Remove(aside)
	return nil
}
