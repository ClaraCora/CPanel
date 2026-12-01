package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

const testMirrorVersion = "v2.0.16+abc012345678"

func testMirror(t *testing.T, version string) (*agentReleaseMirror, map[string][]byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		mirrorVersion: []byte(version + "\n"),
		mirrorBundle:  []byte("CPP test archive"),
	}
	manifest := []byte(fmt.Sprintf("%x  %s\n%x  %s\n", sha256.Sum256(files[mirrorVersion]), mirrorVersion, sha256.Sum256(files[mirrorBundle]), mirrorBundle))
	files[mirrorManifest], files[mirrorManifest+".sig"] = manifest, ed25519.Sign(priv, manifest)
	m := newAgentReleaseMirror(t.TempDir())
	m.verify = func(data, sig []byte) bool { return ed25519.Verify(pub, data, sig) }
	return m, files
}

func mirrorRouter(m *agentReleaseMirror) http.Handler {
	s := &Server{agentMirror: m}
	r := chi.NewRouter()
	r.Get("/ca/wj/releases/{version}/{asset}", s.handleMirroredAgentArtifact)
	return r
}

func testMirrorGet(h http.Handler, version, name string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ca/wj/releases/"+version+"/"+name, nil))
	return rec
}

func TestAgentMirrorPublishesOneCompleteExactRelease(t *testing.T) {
	m, files := testMirror(t, testMirrorVersion)
	var calls atomic.Int32
	reached, allow := make(chan struct{}), make(chan struct{})
	var reachedOnce, allowOnce sync.Once
	finish := func() { allowOnce.Do(func() { close(allow) }) }
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if path.Dir(r.URL.Path) != "/corade-v2.0.16" {
			t.Errorf("unexpected release path %q", r.URL.Path)
		}
		name := path.Base(r.URL.Path)
		if name == mirrorBundle {
			reachedOnce.Do(func() { close(reached) })
			<-allow
		}
		_, _ = w.Write(files[name])
	}))
	defer h.Close()
	defer finish()
	m.base, m.client = h.URL+"/corade-", h.Client()
	router := mirrorRouter(m)
	for _, tc := range [][2]string{{testMirrorVersion, mirrorBundle}, {"latest", mirrorBundle}, {testMirrorVersion, "source-sha.txt"}} {
		if got := testMirrorGet(router, tc[0], tc[1]); got.Code != http.StatusNotFound {
			t.Fatalf("uncached/unknown resource status %d", got.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("public requests triggered upstream fetches")
	}
	for range 12 {
		m.warm(testMirrorVersion)
	}
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("authenticated warmup did not download the immutable tag")
	}
	for name := range files {
		got := testMirrorGet(router, testMirrorVersion, name)
		if got.Code != 503 || got.Header().Get("Retry-After") == "" {
			t.Fatalf("%s was exposed before the bundle completed: %d", name, got.Code)
		}
	}
	finish()
	deadline := time.Now().Add(5 * time.Second)
	for testMirrorGet(router, testMirrorVersion, mirrorBundle).Code != 200 {
		if time.Now().After(deadline) {
			t.Fatal("complete release was never published")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// A fresh process serves the exact bytes without a network connection.
	h.Close()
	restarted := mirrorRouter(newAgentReleaseMirror(filepath.Dir(m.dir)))
	for name, want := range files {
		got := testMirrorGet(restarted, testMirrorVersion, name)
		if got.Code != 200 || got.Body.String() != string(want) {
			t.Fatalf("%s not served intact (status %d)", name, got.Code)
		}
	}
	bundle := files[mirrorBundle]
	req := httptest.NewRequest(http.MethodGet, "/ca/wj/releases/"+testMirrorVersion+"/"+mirrorBundle, nil)
	req.Header.Set("Range", "bytes=5-")
	partial := httptest.NewRecorder()
	restarted.ServeHTTP(partial, req)
	contentRange := fmt.Sprintf("bytes 5-%d/%d", len(bundle)-1, len(bundle))
	if partial.Code != http.StatusPartialContent || partial.Header().Get("Content-Range") != contentRange ||
		partial.Body.String() != string(bundle[5:]) {
		t.Fatalf("invalid resumed response: status %d, headers %v, body %q", partial.Code, partial.Header(), partial.Body.String())
	}
	if got := testMirrorGet(restarted, "v2.0.16+abc012345679", mirrorBundle); got.Code != 404 {
		t.Fatalf("another build ID got status %d", got.Code)
	}
	if n := calls.Load(); n != int32(len(files)) {
		t.Errorf("got %d downloads for one release, want %d", n, len(files))
	}
}

func TestAgentMirrorRejectsUntrustedOrIncompleteSet(t *testing.T) {
	for _, tc := range []struct{ name, version, change string }{
		{"bad signature", testMirrorVersion, mirrorManifest + ".sig"},
		{"changed manifest", testMirrorVersion, mirrorManifest},
		{"other signed build", "v2.0.16+abc012345679", ""},
		{"bad version file", testMirrorVersion, mirrorVersion},
		{"bad archive", testMirrorVersion, mirrorBundle},
		{"truncated response", testMirrorVersion, "truncated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, files := testMirror(t, tc.version)
			if _, ok := files[tc.change]; ok {
				files[tc.change][0] ^= 0xff
			}
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := path.Base(r.URL.Path)
				if name == mirrorBundle && tc.change == "truncated" {
					w.Header().Set("Content-Length", "999")
				}
				_, _ = w.Write(files[name])
			}))
			defer h.Close()
			m.base, m.client = h.URL+"/corade-", h.Client()
			if err := m.populate(t.Context(), testMirrorVersion); err == nil {
				t.Fatal("corrupt/mismatching release accepted")
			}
			if got := testMirrorGet(mirrorRouter(m), testMirrorVersion, mirrorBundle); got.Code != 404 {
				t.Fatalf("failed download visible: %d", got.Code)
			}
			entries, err := os.ReadDir(m.dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("partial publication: %v %v", entries, err)
			}
		})
	}
}

func TestAgentMirrorRecoversAfterTransientFailureWithoutAnotherWarm(t *testing.T) {
	m, files := testMirror(t, testMirrorVersion)
	firstAttempt := make(chan struct{})
	var attempts atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		if name == mirrorManifest && attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			close(firstAttempt)
			return
		}
		_, _ = w.Write(files[name])
	}))
	defer h.Close()
	m.base, m.client = h.URL+"/corade-", h.Client()
	m.warm(testMirrorVersion)
	select {
	case <-firstAttempt:
	case <-time.After(5 * time.Second):
		t.Fatal("no warmup request")
	}
	router := mirrorRouter(m)
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		resp := testMirrorGet(router, testMirrorVersion, mirrorBundle)
		if resp.Code == http.StatusOK {
			if attempts.Load() != 2 || resp.Body.String() != string(files[mirrorBundle]) {
				t.Fatal("unexpected release or extra upstream attempts")
			}
			return
		}
		if resp.Code != http.StatusServiceUnavailable || resp.Header().Get("Retry-After") == "" {
			t.Fatalf("mirror did not remain pending: %d", resp.Code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("mirror failed to recover")
}

func TestAgentMirrorRetryStopsAtWarmupDeadline(t *testing.T) {
	m, _ := testMirror(t, testMirrorVersion)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer h.Close()
	m.base, m.client = h.URL+"/corade-", h.Client()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := m.warmWithRetry(ctx, testMirrorVersion); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline after failed warmup, got %v", err)
	}
}

func TestMirrorEvictsOnlyOldCompletedReleases(t *testing.T) {
	m := newAgentReleaseMirror(t.TempDir())
	const old = "v2.0.14+abcdef012345"
	const recent = "v2.0.15+abcdef012345"
	for _, name := range []string{old, recent, testMirrorVersion, "operator-files"} {
		if err := os.MkdirAll(filepath.Join(m.dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	earlier := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(m.dir, old), earlier, earlier); err != nil {
		t.Fatal(err)
	}
	if err := m.prune(testMirrorVersion); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, entry := range entries {
		kept = append(kept, entry.Name())
	}
	if strings.Join(kept, ",") != "operator-files,"+recent+","+testMirrorVersion {
		t.Fatal(kept)
	}
}
