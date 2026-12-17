// Package upgrade finds a topictree release, downloads one of its files and
// checks it against the release's SHA256SUMS, stages it beside the running
// program and swaps it in. At every moment the program's path holds a complete
// program, old or new: the new file is written whole beside it first and moves
// into place by one rename.
package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DefaultBase is where releases are read from: <base>/latest, and
// <base>/download/v<version>/<file>.
const DefaultBase = "https://github.com/KitSprout/topictree/releases"

var (
	// ErrNoRelease means the release, or the file in it, does not exist (404).
	ErrNoRelease = errors.New("no such release or file")
	// ErrChecksum means a downloaded file does not match its checksum.
	ErrChecksum = errors.New("the download does not match its checksum")
	// ErrSwappedNotSynced is returned by Swap when the target already holds
	// the new program but the folder entry may not be on disk yet.
	ErrSwappedNotSynced = errors.New("the new program is in place but its folder entry may not be on disk yet")
	// ErrNotPutBack is returned by Swap (Windows) when the old program was
	// moved aside, the new one could not be moved in, and the old one could
	// not be put back: the target is missing, and the aside Swap returns
	// holds the old program.
	ErrNotPutBack = errors.New("the old program was moved aside and could not be put back")
)

// Limits on what is read; variables so that tests can lower them.
var (
	maxAsset int64 = 256 << 20
	maxSums  int64 = 64 << 10
)

const (
	connectTimeout = 30 * time.Second
	fileTimeout    = 10 * time.Minute
)

// Set only by the files built with the upgradetest tag.
var (
	baseHook  func() string // a replacement for DefaultBase, "" for none
	allowHTTP bool          // plain http to a local server
	testHooks bool
)

// Base returns where releases are read from.
func Base() string {
	if baseHook != nil {
		if b := baseHook(); b != "" {
			return strings.TrimRight(b, "/")
		}
	}
	return DefaultBase
}

// AssetName is the release file for a system, as the installer names it.
func AssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux", "darwin":
	case "windows":
		if goarch != "amd64" {
			return "", fmt.Errorf("no build of topictree for Windows on %s", goarch)
		}
		return "topictree-windows-amd64.exe", nil
	default:
		return "", fmt.Errorf("no build of topictree for %s: Linux, macOS and Windows only", goos)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return "", fmt.Errorf("no build of topictree for %s: amd64 and arm64 only", goarch)
	}
	return "topictree-" + goos + "-" + goarch, nil
}

// Release reads one release host.
type Release struct {
	Base      string
	UserAgent string
	Client    *http.Client
}

// New returns a Release for Base(): TLS 1.2 or later, 30 s to connect, 10 min
// for a file, redirects followed only to https addresses.
func New(userAgent string) *Release {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: connectTimeout}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: connectTimeout,
		ForceAttemptHTTP2:   true,
	}
	return &Release{
		Base:      Base(),
		UserAgent: userAgent,
		Client:    &http.Client{Transport: tr, Timeout: fileTimeout, CheckRedirect: checkRedirect},
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" && !allowHTTP {
		return fmt.Errorf("refusing a redirect to %s: only https is followed", req.URL.Redacted())
	}
	return nil
}

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// cleanVersion accepts X.Y.Z or vX.Y.Z and returns X.Y.Z.
func cleanVersion(v string) (string, error) {
	v = strings.TrimPrefix(v, "v")
	if !versionRE.MatchString(v) {
		return "", fmt.Errorf("%q is not a version: use X.Y.Z or vX.Y.Z", v)
	}
	return v, nil
}

func (r *Release) base() (string, error) {
	b := strings.TrimRight(r.Base, "/")
	if !strings.HasPrefix(b, "https://") && !(allowHTTP && strings.HasPrefix(b, "http://")) {
		return "", fmt.Errorf("the release address %s is not an https address", b)
	}
	return b, nil
}

func (r *Release) request(ctx context.Context, u string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", r.UserAgent)
	return req, nil
}

// Latest returns the version of the newest release, read from the redirect of
// <base>/latest.
func (r *Release) Latest(ctx context.Context) (string, error) {
	b, err := r.base()
	if err != nil {
		return "", err
	}
	req, err := r.request(ctx, b+"/latest")
	if err != nil {
		return "", err
	}
	c := *r.Client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", ErrNoRelease
	}
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return "", fmt.Errorf("%s/latest answered %s, not a redirect to a release", b, resp.Status)
	}
	loc, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("%s/latest redirected without a usable address: %v", b, err)
	}
	p := loc.Path
	i := strings.LastIndex(p, "/tag/")
	if i < 0 || !strings.HasPrefix(p[i+5:], "v") || strings.Contains(p[i+5:], "/") {
		return "", fmt.Errorf("%s/latest redirected to %s, not to a release tag", b, loc.Redacted())
	}
	v, err := cleanVersion(p[i+5:])
	if err != nil {
		return "", fmt.Errorf("%s/latest redirected to %s: %v", b, loc.Redacted(), err)
	}
	return v, nil
}

// get reads one file of a release, at most limit bytes.
func (r *Release) get(ctx context.Context, version, name string, limit int64) ([]byte, error) {
	v, err := cleanVersion(version)
	if err != nil {
		return nil, err
	}
	b, err := r.base()
	if err != nil {
		return nil, err
	}
	u := b + "/download/v" + v + "/" + url.PathEscape(name)
	req, err := r.request(ctx, u)
	if err != nil {
		return nil, err
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// a client without the redirect rule must not leave https either
	if resp.Request != nil && resp.Request.URL.Scheme != "https" && !allowHTTP {
		return nil, fmt.Errorf("the answer for %s came from %s, not an https address", u, resp.Request.URL.Redacted())
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", ErrNoRelease, name)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", u, resp.Status)
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("%s is larger than the %d bytes allowed", name, limit)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than the %d bytes allowed", name, limit)
	}
	return data, nil
}

// Sums returns the release's SHA256SUMS as file name to lower-case hex digest.
// A file that has any line it cannot read as `<hex>  <name>` or
// `<hex> *<name>` is refused whole, as is an empty one.
func (r *Release) Sums(ctx context.Context, version string) (map[string]string, error) {
	data, err := r.get(ctx, version, "SHA256SUMS", maxSums)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 || !isHex64(f[0]) {
			return nil, errors.New("SHA256SUMS is not a list of checksums (an unexpected page from the network?)")
		}
		m[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
	}
	if len(m) == 0 {
		return nil, errors.New("SHA256SUMS holds no checksums")
	}
	return m, nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// Fetch downloads a release file and returns it only when its SHA-256 equals
// want (hex); otherwise it returns ErrChecksum and no data.
func (r *Release) Fetch(ctx context.Context, version, asset, want string) ([]byte, error) {
	data, err := r.get(ctx, version, asset, maxAsset)
	if err != nil {
		return nil, err
	}
	got := sha256hex(data)
	if !strings.EqualFold(got, want) {
		return nil, fmt.Errorf("%w: %s is %s, want %s", ErrChecksum, asset, got, strings.ToLower(want))
	}
	return data, nil
}

// Stage writes data beside target as a complete, synced, executable file and
// returns its path. The target is not touched.
func Stage(target string, data []byte) (string, error) {
	pattern := "." + filepath.Base(target) + ".new-*" + stagedSuffix
	f, err := os.CreateTemp(filepath.Dir(target), pattern)
	if err != nil {
		return "", err
	}
	name := f.Name()
	_, err = io.Copy(f, bytes.NewReader(data))
	if err == nil {
		err = f.Chmod(0o755)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

// Leftovers lists the staged files beside target that an earlier run or the
// installer left: .<name>.new-* and .<name>.new.*.
func Leftovers(target string) []string {
	dir, base := filepath.Split(target)
	if dir == "" {
		dir = "."
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, "."+base+".new-") || strings.HasPrefix(n, "."+base+".new.") {
			out = append(out, filepath.Join(dir, n))
		}
	}
	sort.Strings(out)
	return out
}

func sha256hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ProgramMarker is a text every release of topictree since 0.10 holds: a file
// that holds it is a copy of the program, one that does not is someone else's.
const ProgramMarker = "topictree init does not take %s; usage:"

// maxProgram is the largest file read for the marker.
const maxProgram = 64 << 20

// isOldProgram says whether p is a regular file, not a link, that holds the
// marker: an old copy of topictree, which Swap may remove.
func isOldProgram(p string) bool {
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxProgram {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxProgram+1))
	return err == nil && int64(len(b)) <= maxProgram && bytes.Contains(b, []byte(ProgramMarker))
}

// MaxAsides is how many names a replaced program file is put aside under on
// Windows: the swap picks among them and the cleanup removes them, so no
// aside is left that the cleanup never reaches.
const MaxAsides = 20

// AsideNames are the names a replaced file is put aside under, in order:
// f.old, then f.old-2 to f.old-<MaxAsides>.
func AsideNames(f string) []string {
	out := []string{f + ".old"}
	for i := 2; i <= MaxAsides; i++ {
		out = append(out, fmt.Sprintf("%s.old-%d", f, i))
	}
	return out
}
