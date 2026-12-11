package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"topictree/internal/upgrade"
)

// binaryMarker is a text every release of topictree since 0.10 holds, which
// names a file in a link folder as a topictree binary (the same text names an
// old copy of the program that the upgrade swap may remove).
const binaryMarker = upgrade.ProgramMarker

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

// makeSymlink makes a symbolic link; a variable, so that a test can have it
// fail as Windows does for a user without the right.
var makeSymlink = os.Symlink

// hardLinkHow is how makeCmd and renewStaleLink describe a hard link.
const hardLinkHow = "a hard link (topictree upgrade renews it; after replacing the program another way, run topictree init again)"

// linkTo makes f lead to self: a symbolic link where one can be made (on
// Windows that needs Developer Mode or a right few users have), else a hard
// link where hard says so. how says which.
func linkTo(self, f string, hard bool) (how string, err error) {
	err = makeSymlink(self, f)
	if err == nil {
		return "a link", nil
	}
	if hard {
		if err = os.Link(self, f); err == nil {
			return hardLinkHow, nil
		}
	}
	return "", err
}

// renewStaleLink replaces the file f (a short command left on another
// topictree: on Windows, a hard link) with a link to self, a symbolic one
// where it can be made, else a hard one: f moves aside under a free name
// (f.old, or the next when the user has a file of that name), the link is
// made, and the old file is removed (left for a later run when Windows holds
// it open). When no link can be made, f is put back. how says which link.
func renewStaleLink(f, self string) (how string, err error) {
	if fi, err := os.Stat(self); err != nil || !fi.Mode().IsRegular() {
		if err == nil {
			err = fmt.Errorf("%s is not a file", self)
		}
		return "", err
	}
	aside := ""
	for _, a := range asideNames(f) {
		_, err := os.Lstat(a)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && isTopicTreeBinary(a) && os.Remove(a) == nil) {
			aside = a
			break
		}
	}
	if aside == "" {
		return "", fmt.Errorf("every name %s.old… is taken", f)
	}
	if err := os.Rename(f, aside); err != nil {
		return "", err
	}
	how, err = linkTo(self, f, true)
	if err != nil {
		if rerr := os.Rename(aside, f); rerr != nil {
			return "", fmt.Errorf("%v; and %s could not be put back (%v): it is at %s", err, f, rerr, aside)
		}
		return "", err
	}
	_ = os.Remove(aside)
	return how, nil
}
