// Package sysroots reads the certificate authorities this computer itself
// trusts: Windows' certificate stores, a Mac's System keychain. A company that
// re-signs HTTPS on its network puts its own authority there, which is why a
// browser on the computer trusts what the network hands it.
//
// Spark adds them to the list it gives the tools that carry a list of their
// own and read no system store (the AWS CLI, the sign-in helpers), so that
// those trust what the browser trusts.
package sysroots

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"time"
)

// Roots returns, as DER, every authority this computer trusts that is valid
// now, each once. A store that cannot be read is passed over; ctx ends the
// reading early.
func Roots(ctx context.Context) [][]byte { return usable(read(ctx), time.Now()) }

// usable keeps the certificates that parse, are valid at now, and can sign
// another: an authority, or one that signed itself (an old root, or a
// certificate the member trusted on its own). Each is kept once.
func usable(ders [][]byte, now time.Time) [][]byte {
	seen := map[[32]byte]bool{}
	var out [][]byte
	for _, der := range ders {
		sum := sha256.Sum256(der)
		if seen[sum] {
			continue
		}
		seen[sum] = true
		cert, err := x509.ParseCertificate(der)
		if err != nil || now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
			continue
		}
		if !(cert.BasicConstraintsValid && cert.IsCA) && !bytes.Equal(cert.RawSubject, cert.RawIssuer) {
			continue
		}
		out = append(out, der)
	}
	return out
}
