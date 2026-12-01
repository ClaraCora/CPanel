package store

import "testing"

func TestLegacyBatchRetriesOnlyUnambiguousDownloadFailures(t *testing.T) {
	const old = "v2.0.16+012345abcdef"
	const target = "v2.0.17+abcdef012345"
	const timeout = "curl: (28) Operation timed out after 120089 milliseconds with 1370563 out of 104825534 bytes received"
	const tls = "curl: (35) TLS connect error: error:0A000126:SSL routines::unexpected eof while reading"
	const switchSource = "[corade] GitHub download unavailable; switching to the panel's signed CPP package for " + target
	for _, message := range []string{timeout, tls, "[corade] detected init system: systemd [corade] downloading ClaraCora/CPP release " + target + " " + timeout + " " + switchSource + " " + tls + " [corade] ERROR: panel upgrade failed; see the installer result above", "panel download failed for corade-offline-linux.tar.gz (curl 28, HTTP 206)"} {
		if !legacyDownloadRetryable(old, target, message) {
			t.Fatalf("rejected known transport error %q", message)
		}
	}
	for _, message := range []string{timeout + " " + switchSource, "certificate verification failed " + timeout, timeout + " signature verification failed", timeout + " mismatched version", "curl: (6) Could not resolve host: https://test:user@example.org/?secret=abc", timeout + " rolling back", timeout + " service failed to start", "curl: (60) SSL certificate problem", "curl: (35) client certificate required", "upgrade did not produce a terminal result", "panel download failed for agent-version.txt (curl 60, HTTP 000)", "curl: (22) The requested URL returned error: 401"} {
		if legacyDownloadRetryable(old, target, message) {
			t.Fatalf("retried ambiguous or permanent failure %q", message)
		}
	}
	for _, pair := range [][2]string{{target, "v2.0.18+deadbeefcafe"}, {old, "v2.0.15+abcdef012345"}, {old, "v2.0.17"}, {"", target}} {
		if legacyDownloadRetryable(pair[0], pair[1], timeout) {
			t.Fatalf("retried unsupported transition %q -> %q", pair[0], pair[1])
		}
	}
}
