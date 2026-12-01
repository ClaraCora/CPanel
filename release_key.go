// Package cpanel holds the public key shared by the panel's release workflow
// and its read-only mirror of signed CPP artifacts.
package cpanel

import (
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
)

//go:embed release-public-key.pem
var releaseKeyPEM []byte

// VerifyReleaseSignature checks the original CPP release manifest.
func VerifyReleaseSignature(manifest, signature []byte) bool {
	block, _ := pem.Decode(releaseKeyPEM)
	if block == nil {
		return false
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	public, ok := key.(ed25519.PublicKey)
	return err == nil && ok && ed25519.Verify(public, manifest, signature)
}
