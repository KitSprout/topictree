package main

import (
	"bytes"
	"errors"
	"fmt"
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
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if fi.Size() > maxBinarySize {
		return false // far larger than any release; not read
	}
	b, err := os.ReadFile(path)
	return err == nil && bytes.Contains(b, []byte(binaryMarker))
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
