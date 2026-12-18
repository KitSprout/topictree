package upgrade

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// mustWrite writes a file of a test's set-up and stops the test when it fails.
func mustWrite(t *testing.T, name string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(name, data, perm); err != nil {
		t.Fatal(err)
	}
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// tlsRelease serves a fake release host over TLS and returns a Release that
// talks to it with the redirect rule of New.
func tlsRelease(t *testing.T, h http.Handler) *Release {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	r := New("topictree/test")
	c := srv.Client()
	c.CheckRedirect = checkRedirect
	r.Client = c
	r.Base = srv.URL
	return r
}

func TestAssetName(t *testing.T) {
	ok := map[[2]string]string{
		{"linux", "amd64"}:   "topictree-linux-amd64",
		{"linux", "arm64"}:   "topictree-linux-arm64",
		{"darwin", "amd64"}:  "topictree-darwin-amd64",
		{"darwin", "arm64"}:  "topictree-darwin-arm64",
		{"windows", "amd64"}: "topictree-windows-amd64.exe",
	}
	for k, want := range ok {
		got, err := AssetName(k[0], k[1])
		if err != nil || got != want {
			t.Errorf("AssetName(%s,%s) = %q, %v; want %q", k[0], k[1], got, err, want)
		}
	}
	for _, k := range [][2]string{{"windows", "arm64"}, {"freebsd", "amd64"}, {"linux", "386"}} {
		if got, err := AssetName(k[0], k[1]); err == nil {
			t.Errorf("AssetName(%s,%s) = %q; want an error", k[0], k[1], got)
		}
	}
}

func TestLatestFromRedirect(t *testing.T) {
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/latest" {
			http.NotFound(w, q)
			return
		}
		if q.Header.Get("User-Agent") != "topictree/test" {
			t.Errorf("User-Agent = %q", q.Header.Get("User-Agent"))
		}
		http.Redirect(w, q, "/tag/v0.14.1", http.StatusFound)
	}))
	got, err := r.Latest(context.Background())
	if err != nil || got != "0.14.1" {
		t.Fatalf("Latest = %q, %v", got, err)
	}
}

func TestLatestRefusesOddAnswers(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"portal page": func(w http.ResponseWriter, q *http.Request) { w.Write([]byte("<html>sign in</html>")) },
		"bad tag":     func(w http.ResponseWriter, q *http.Request) { http.Redirect(w, q, "/tag/nightly", http.StatusFound) },
		"no release":  func(w http.ResponseWriter, q *http.Request) { http.NotFound(w, q) },
	} {
		r := tlsRelease(t, h)
		if got, err := r.Latest(context.Background()); err == nil {
			t.Errorf("%s: Latest = %q; want an error", name, got)
		}
	}
}

func TestSumsParse(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/download/v0.14.1/SHA256SUMS" {
			http.NotFound(w, q)
			return
		}
		w.Write([]byte(a + "  topictree-linux-amd64\n" + b + " *topictree-windows-amd64.exe\n\n"))
	}))
	m, err := r.Sums(context.Background(), "v0.14.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["topictree-linux-amd64"] != a || m["topictree-windows-amd64.exe"] != b {
		t.Fatalf("Sums = %v", m)
	}
	if _, err := r.Sums(context.Background(), "0.99.0"); !errors.Is(err, ErrNoRelease) {
		t.Errorf("missing release: err = %v; want ErrNoRelease", err)
	}
}

func TestSumsUnparsable(t *testing.T) {
	for name, body := range map[string]string{
		"html":      "<!doctype html><html><body>Please sign in</body></html>",
		"empty":     "",
		"short":     "abc  topictree-linux-amd64\n",
		"one field": strings.Repeat("a", 64) + "\n",
		"mixed":     strings.Repeat("a", 64) + "  x\n<html>\n",
	} {
		r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Write([]byte(body)) }))
		if m, err := r.Sums(context.Background(), "0.14.1"); err == nil {
			t.Errorf("%s: Sums = %v; want an error", name, m)
		}
	}
}

func TestFetchChecksum(t *testing.T) {
	body := []byte("\x7fELF the program")
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/download/v0.14.1/topictree-linux-amd64" {
			http.NotFound(w, q)
			return
		}
		w.Write(body)
	}))
	got, err := r.Fetch(context.Background(), "0.14.1", "topictree-linux-amd64", sum(body))
	if err != nil || string(got) != string(body) {
		t.Fatalf("Fetch = %q, %v", got, err)
	}
	got, err = r.Fetch(context.Background(), "v0.14.1", "topictree-linux-amd64", strings.ToUpper(sum(body)))
	if err != nil || got == nil {
		t.Errorf("upper-case checksum: %v", err)
	}
	got, err = r.Fetch(context.Background(), "0.14.1", "topictree-linux-amd64", sum([]byte("other")))
	if !errors.Is(err, ErrChecksum) || got != nil {
		t.Errorf("mismatch: %q, %v; want nil, ErrChecksum", got, err)
	}
	if _, err = r.Fetch(context.Background(), "0.14.1", "topictree-linux-arm64", sum(body)); !errors.Is(err, ErrNoRelease) {
		t.Errorf("missing asset: %v; want ErrNoRelease", err)
	}
}

func TestFetchHTMLInsteadOfBinary(t *testing.T) {
	prog := []byte("the real program")
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>Welcome to the guest network</html>"))
	}))
	got, err := r.Fetch(context.Background(), "0.14.1", "topictree-linux-amd64", sum(prog))
	if !errors.Is(err, ErrChecksum) || got != nil {
		t.Fatalf("Fetch = %q, %v; want nil, ErrChecksum", got, err)
	}
	if _, err := r.Sums(context.Background(), "0.14.1"); err == nil {
		t.Error("Sums accepted an HTML page")
	}
}

func TestFetchSizeCap(t *testing.T) {
	old := maxAsset
	maxAsset = 100
	defer func() { maxAsset = old }()
	big := []byte(strings.Repeat("x", 101))
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Write(big) }))
	if got, err := r.Fetch(context.Background(), "0.14.1", "a", sum(big)); err == nil || errors.Is(err, ErrChecksum) {
		t.Errorf("over the cap: %d bytes, %v; want a size error", len(got), err)
	}
	// no Content-Length: the body is cut at the cap while it is read
	r = tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		for i := 0; i < 20; i++ {
			w.Write(big[:10])
			w.(http.Flusher).Flush()
		}
	}))
	if got, err := r.Fetch(context.Background(), "0.14.1", "a", sum(big)); err == nil || errors.Is(err, ErrChecksum) {
		t.Errorf("chunked past the cap: %d bytes, %v; want a size error", len(got), err)
	}
	ok := big[:100]
	r = tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Write(ok) }))
	if _, err := r.Fetch(context.Background(), "0.14.1", "a", sum(ok)); err != nil {
		t.Errorf("at the cap: %v", err)
	}

	oldS := maxSums
	maxSums = 10
	defer func() { maxSums = oldS }()
	r = tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Write([]byte(strings.Repeat("a", 64) + "  topictree-linux-amd64\n"))
	}))
	if _, err := r.Sums(context.Background(), "0.14.1"); err == nil {
		t.Error("Sums read past its cap")
	}
}

func TestRedirectToHTTPRefused(t *testing.T) {
	if testHooks {
		t.Skip("plain http is allowed under upgradetest")
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		t.Error("the http host was contacted")
		w.Write([]byte("x"))
	}))
	defer plain.Close()
	r := tlsRelease(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, plain.URL+"/x", http.StatusFound)
	}))
	if got, err := r.Fetch(context.Background(), "0.14.1", "a", sum([]byte("x"))); err == nil {
		t.Errorf("Fetch followed a redirect to http: %q", got)
	}
	if got, err := r.Sums(context.Background(), "0.14.1"); err == nil {
		t.Errorf("Sums followed a redirect to http: %v", got)
	}
	r.Base = plain.URL
	if _, err := r.Fetch(context.Background(), "0.14.1", "a", sum([]byte("x"))); err == nil {
		t.Error("Fetch used an http base")
	}
}

func TestNewLimits(t *testing.T) {
	r := New("topictree/1")
	if r.Base != DefaultBase || r.UserAgent != "topictree/1" || r.Client == nil || r.Client.CheckRedirect == nil {
		t.Fatalf("New = %+v", r)
	}
	if r.Client.Timeout != fileTimeout {
		t.Errorf("Client.Timeout = %v; want %v", r.Client.Timeout, fileTimeout)
	}
	tr, ok := r.Client.Transport.(*http.Transport)
	if !ok || tr.TLSClientConfig == nil {
		t.Fatalf("Client.Transport is %T without a TLS config", r.Client.Transport)
	}
	if tr.TLSClientConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion = %#x; want TLS 1.2 (%#x)", tr.TLSClientConfig.MinVersion, tls.VersionTLS12)
	}
}

func TestBaseIgnoresEnvWithoutTag(t *testing.T) {
	if testHooks {
		t.Skip("built with upgradetest")
	}
	t.Setenv("TT_TEST_RELEASE_BASE", "http://127.0.0.1:1/x")
	if Base() != DefaultBase || New("x").Base != DefaultBase {
		t.Errorf("Base() = %q; want the default", Base())
	}
}

func TestStageLeavesTargetAlone(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	staged, err := Stage(target, []byte("new program"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(staged) != dir || !strings.HasPrefix(filepath.Base(staged), ".topictree.new-") {
		t.Errorf("staged = %s", staged)
	}
	if runtime.GOOS == "windows" && !strings.HasSuffix(staged, ".exe") {
		t.Errorf("staged %s lacks .exe", staged)
	}
	if b, _ := os.ReadFile(staged); string(b) != "new program" {
		t.Errorf("staged holds %q", b)
	}
	if st, _ := os.Stat(staged); runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
		t.Errorf("staged mode = %v", st.Mode().Perm())
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("target changed before Swap: %q", b)
	}
	if l := Leftovers(target); len(l) != 1 || l[0] != staged {
		t.Errorf("Leftovers = %v; want [%s]", l, staged)
	}
}

func TestLeftovers(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree")
	for _, n := range []string{"topictree", ".topictree.new-123", ".topictree.new.4567", ".other.new-1", "topictree.new-1", ".topictree.old"} {
		mustWrite(t, filepath.Join(dir, n), nil, 0o644)
	}
	got := Leftovers(target)
	want := []string{filepath.Join(dir, ".topictree.new-123"), filepath.Join(dir, ".topictree.new.4567")}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("Leftovers = %v; want %v", got, want)
	}
	if l := Leftovers(filepath.Join(dir, "missing", "topictree")); len(l) != 0 {
		t.Errorf("Leftovers in a missing folder = %v", l)
	}
}

func TestSwap(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree")
	mustWrite(t, target, []byte("old"), 0o755)
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	aside, err := Swap(staged, target)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target holds %q", b)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Errorf("staged file left: %v", err)
	}
	if runtime.GOOS == "windows" {
		if b, _ := os.ReadFile(aside); string(b) != "old" {
			t.Errorf("aside %q holds %q", aside, b)
		}
	} else if aside != "" {
		t.Errorf("aside = %q off Windows", aside)
	}
}

func TestSwapMissingStagedKeepsTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree")
	mustWrite(t, target, []byte("old"), 0o755)
	if _, err := Swap(filepath.Join(dir, "nothing"), target); err == nil {
		t.Fatal("Swap of a missing file succeeded")
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("target holds %q after a failed swap", b)
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
			t.Errorf("aside left after a failed swap: %v", err)
		}
	}
}

// Only a regular file holding the marker is an old copy of the program, which
// a Windows swap may remove to free its aside name; a user's own file of that
// name, a folder and a link are not.
func TestIsOldProgram(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "topictree.old")
	mine := filepath.Join(dir, "mine.old")
	mustWrite(t, old, []byte("xx "+ProgramMarker+" yy"), 0o755)
	mustWrite(t, mine, []byte("my own notes"), 0o644)
	os.Mkdir(filepath.Join(dir, "folder.old"), 0o755)
	if !IsOldProgram(old) {
		t.Error("a file with the marker is not an old program")
	}
	for _, p := range []string{mine, filepath.Join(dir, "folder.old"), filepath.Join(dir, "missing.old")} {
		if IsOldProgram(p) {
			t.Errorf("%s is taken for an old program", p)
		}
	}
	link := filepath.Join(dir, "link.old")
	if os.Symlink(old, link) == nil && IsOldProgram(link) {
		t.Error("a link to an old program is taken for one")
	}
}

// A file over the size cap is not read; one at the cap is, also when the
// marker is the last text in it.
func TestIsOldProgramSizeCap(t *testing.T) {
	f := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(f, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(f, maxProgram); err != nil {
		t.Fatal(err)
	}
	h, err := os.OpenFile(f, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteAt([]byte(ProgramMarker), maxProgram-int64(len(ProgramMarker))); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if !IsOldProgram(f) {
		t.Error("a file at the cap, the marker at its end, is not read")
	}
	if err := os.Truncate(f, maxProgram+1); err != nil {
		t.Fatal(err)
	}
	if IsOldProgram(f) {
		t.Error("a file over the cap is taken for an old program")
	}
}

func TestAsideNames(t *testing.T) {
	got := AsideNames("/x/topictree.exe")
	if len(got) != MaxAsides || got[0] != "/x/topictree.exe.old" || got[1] != "/x/topictree.exe.old-2" || got[MaxAsides-1] != fmt.Sprintf("/x/topictree.exe.old-%d", MaxAsides) {
		t.Errorf("AsideNames = %q", got)
	}
}
