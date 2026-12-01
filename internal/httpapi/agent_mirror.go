package httpapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"cpanel"
	"github.com/go-chi/chi/v5"
)

const (
	cppReleaseBase     = "https://github.com/ClaraCora/CPP/releases/download/corade-"
	mirrorManifest     = "release-manifest.sha256"
	mirrorVersion      = "agent-version.txt"
	mirrorBundle       = "corade-offline-linux.tar.gz"
	mirrorWarmTimeout  = 4 * time.Minute
	mirrorServeTimeout = 30 * time.Minute // Agent's entire mirrored download budget.
)

var errMirrorUpstream = errors.New("temporary CPP download failure")
var mirrorVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+\+[0-9a-f]{12}$`)
var mirrorFilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var mirrorAssetLimits = map[string]int64{
	mirrorManifest: 64 << 10, mirrorManifest + ".sig": ed25519.SignatureSize,
	mirrorVersion: 256, mirrorBundle: 512 << 20,
}

type agentReleaseMirror struct {
	dir    string
	client *http.Client
	base   string
	verify func([]byte, []byte) bool
	slots  chan struct{}

	mu         sync.Mutex
	loading    string
	next       string
	failed     string
	retryAfter time.Time
}

func newAgentReleaseMirror(dir string) *agentReleaseMirror {
	if dir == "" {
		return nil
	}
	return &agentReleaseMirror{
		dir: filepath.Join(dir, "releases"), base: cppReleaseBase,
		client: &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return errors.New("invalid CPP release redirect")
			}
			return nil
		}},
		verify: cpanel.VerifyReleaseSignature, slots: make(chan struct{}, 32),
	}
}

// A release identified by the admin workflow or a dispatched task may populate
// the cache. An arbitrary public download request must never initiate a fetch.
func (m *agentReleaseMirror) warm(version string) {
	if m == nil || len(version) > 128 || !mirrorVersionPattern.MatchString(version) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loading == version || (m.failed == version && time.Now().Before(m.retryAfter)) {
		return
	}
	if info, err := os.Lstat(filepath.Join(m.dir, version)); err == nil && info.IsDir() {
		return // The complete set is published with a single directory rename.
	}
	if m.loading != "" {
		m.next = version
		return
	}
	m.loading = version
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), mirrorWarmTimeout)
		defer cancel()
		err := m.warmWithRetry(ctx, version)
		m.mu.Lock()
		if err != nil {
			m.failed, m.retryAfter = version, time.Now().Add(15*time.Second)
			slog.Warn("could not cache signed Agent release", "version", version, "error", err)
		}
		next := m.next
		m.loading, m.next = "", ""
		m.mu.Unlock()
		m.warm(next)
	}()
}

func (m *agentReleaseMirror) warmWithRetry(ctx context.Context, version string) error {
	// Keep the version pending across transient failures. Agents polling for a
	// dispatched release get Retry-After even when no admin page remains open.
	for delay := 3 * time.Second; ; delay = min(2*delay, 30*time.Second) {
		err := m.populate(ctx, version)
		if !errors.Is(err, errMirrorUpstream) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %v", ctx.Err(), err)
		case <-time.After(delay):
		}
	}
}

func (m *agentReleaseMirror) populate(ctx context.Context, version string) error {
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(m.dir, ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	tag, _, _ := strings.Cut(version, "+")
	base := m.base + tag + "/"
	download := func(name string, dst io.Writer) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
		if err != nil {
			return err
		}
		res, err := m.client.Do(req)
		if err != nil {
			return fmt.Errorf("%w for %s: %v", errMirrorUpstream, name, err)
		}
		defer res.Body.Close()
		limit := mirrorAssetLimits[name]
		if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusRequestTimeout ||
			res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
			return fmt.Errorf("%w for %s (status %d)", errMirrorUpstream, name, res.StatusCode)
		}
		if res.StatusCode != http.StatusOK || res.ContentLength > limit {
			return fmt.Errorf("invalid CPP response for %s (status %d, length %d)", name, res.StatusCode, res.ContentLength)
		}
		n, err := io.Copy(dst, io.LimitReader(res.Body, limit+1))
		if err != nil {
			var localError *os.PathError
			if errors.As(err, &localError) {
				return err
			}
			return fmt.Errorf("%w for %s: %v", errMirrorUpstream, name, err)
		}
		if n < 1 || n > limit {
			return fmt.Errorf("invalid length for %s", name)
		}
		return nil
	}
	var manifest, sig, signedVersion bytes.Buffer
	for _, item := range []struct {
		name string
		buf  *bytes.Buffer
	}{{mirrorManifest, &manifest}, {mirrorManifest + ".sig", &sig}, {mirrorVersion, &signedVersion}} {
		if err := download(item.name, item.buf); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, item.name), item.buf.Bytes(), 0600); err != nil {
			return err
		}
	}
	if !m.verify(manifest.Bytes(), sig.Bytes()) {
		return errors.New("CPP manifest signature mismatch")
	}
	digests, err := mirrorDigests(manifest.String())
	if err != nil {
		return err
	}
	if strings.TrimSpace(signedVersion.String()) != version || fmt.Sprintf("%x", sha256.Sum256(signedVersion.Bytes())) != digests[mirrorVersion] {
		return errors.New("CPP signed Agent version mismatch")
	}
	expected := digests[mirrorBundle]
	if expected == "" {
		return errors.New("CPP manifest has no offline bundle")
	}
	f, err := os.Create(filepath.Join(stage, mirrorBundle))
	if err != nil {
		return err
	}
	hash := sha256.New()
	err = download(mirrorBundle, io.MultiWriter(f, hash))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("CPP offline bundle digest mismatch")
	}
	if err := os.Rename(stage, filepath.Join(m.dir, version)); err != nil {
		return err
	}
	return m.prune(version)
}

func mirrorDigests(manifest string) (map[string]string, error) {
	out := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSuffix(manifest, "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || !mirrorFilePattern.MatchString(fields[1]) || len(fields[0]) != sha256.Size*2 {
			return nil, errors.New("invalid CPP manifest entry")
		}
		if _, err := hex.DecodeString(fields[0]); err != nil || out[fields[1]] != "" {
			return nil, errors.New("invalid or duplicate CPP digest")
		}
		out[fields[1]] = strings.ToLower(fields[0])
	}
	return out, nil
}

func (m *agentReleaseMirror) prune(current string) error {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return err
	}
	var older []os.FileInfo
	for _, entry := range entries {
		if entry.Name() == current || !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".staging-") && time.Since(info.ModTime()) > 2*mirrorWarmTimeout {
			if err := os.RemoveAll(filepath.Join(m.dir, info.Name())); err != nil {
				return err
			}
		} else if mirrorVersionPattern.MatchString(entry.Name()) {
			older = append(older, info)
		}
	}
	sort.Slice(older, func(i, j int) bool { return older[i].ModTime().After(older[j].ModTime()) })
	for i := 1; i < len(older); i++ {
		if err := os.RemoveAll(filepath.Join(m.dir, older[i].Name())); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) handleMirroredAgentArtifact(w http.ResponseWriter, r *http.Request) {
	m := s.agentMirror
	version, name := chi.URLParam(r, "version"), chi.URLParam(r, "asset")
	if m == nil || len(version) > 128 || !mirrorVersionPattern.MatchString(version) || mirrorAssetLimits[name] == 0 {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	pending := m.loading == version || m.next == version
	m.mu.Unlock()
	root, err := os.OpenRoot(m.dir)
	if err == nil {
		defer root.Close()
		var f *os.File
		f, err = root.Open(filepath.Join(version, name))
		if err == nil {
			defer f.Close()
			info, statErr := f.Stat()
			if statErr != nil || !info.Mode().IsRegular() || info.Size() > mirrorAssetLimits[name] {
				http.NotFound(w, r)
				return
			}
			select {
			case m.slots <- struct{}{}:
				defer func() { <-m.slots }()
			default:
				w.Header().Set("Retry-After", "3")
				http.Error(w, "Agent release mirror busy", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			deadline := http.NewResponseController(w)
			if deadline.SetWriteDeadline(time.Now().Add(mirrorServeTimeout)) == nil {
				defer deadline.SetWriteDeadline(time.Time{})
			}
			http.ServeContent(w, r, name, info.ModTime(), f)
			return
		}
	}
	if pending {
		w.Header().Set("Retry-After", "3")
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Preparing signed Agent release", http.StatusServiceUnavailable)
		return
	}
	http.NotFound(w, r)
}
