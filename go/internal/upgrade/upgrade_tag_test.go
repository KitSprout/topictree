//go:build upgradetest

package upgrade

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBaseFromEnvUnderTag(t *testing.T) {
	t.Setenv("TT_TEST_RELEASE_BASE", "http://127.0.0.1:9/rel")
	if Base() != "http://127.0.0.1:9/rel" || New("x").Base != "http://127.0.0.1:9/rel" {
		t.Errorf("Base() = %q", Base())
	}
	t.Setenv("TT_TEST_RELEASE_BASE", "")
	if Base() != DefaultBase {
		t.Errorf("Base() = %q with the variable empty", Base())
	}
}

func TestPlainHTTPUnderTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/rel/latest":
			http.Redirect(w, q, "/rel/tag/v1.2.3", http.StatusFound)
		case "/rel/download/v1.2.3/a":
			http.Redirect(w, q, "/elsewhere", http.StatusFound)
		case "/elsewhere":
			w.Write([]byte("hello"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	t.Setenv("TT_TEST_RELEASE_BASE", srv.URL+"/rel")
	r := New("topictree/test")
	if v, err := r.Latest(context.Background()); err != nil || v != "1.2.3" {
		t.Fatalf("Latest = %q, %v", v, err)
	}
	if b, err := r.Fetch(context.Background(), "1.2.3", "a", sum([]byte("hello"))); err != nil || string(b) != "hello" {
		t.Fatalf("Fetch = %q, %v", b, err)
	}
}
