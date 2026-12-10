//go:build windows

package sysroots

import (
	"bytes"
	"context"
	"crypto/sha256"
	"unsafe"

	"golang.org/x/sys/windows"
)

type store struct {
	location uint32
	name     string
}

// The stores of trusted roots, the member's and the machine's, the ones a
// company's group policy fills among them, and the third-party roots Windows
// fetches as it needs them. A certificate the computer was told to distrust is
// left out whichever store holds it.
var (
	trusted = []store{
		{windows.CERT_SYSTEM_STORE_CURRENT_USER, "Root"},
		{windows.CERT_SYSTEM_STORE_CURRENT_USER_GROUP_POLICY, "Root"},
		{windows.CERT_SYSTEM_STORE_LOCAL_MACHINE, "Root"},
		{windows.CERT_SYSTEM_STORE_LOCAL_MACHINE_GROUP_POLICY, "Root"},
		{windows.CERT_SYSTEM_STORE_LOCAL_MACHINE_ENTERPRISE, "Root"},
		{windows.CERT_SYSTEM_STORE_LOCAL_MACHINE, "AuthRoot"},
	}
	distrusted = []store{
		{windows.CERT_SYSTEM_STORE_CURRENT_USER, "Disallowed"},
		{windows.CERT_SYSTEM_STORE_LOCAL_MACHINE, "Disallowed"},
	}
)

// read takes a moment at most, so ctx is not looked at.
func read(context.Context) [][]byte {
	refused := map[[32]byte]bool{}
	for _, s := range distrusted {
		for _, der := range s.certificates() {
			refused[sha256.Sum256(der)] = true
		}
	}
	var out [][]byte
	for _, s := range trusted {
		for _, der := range s.certificates() {
			if !refused[sha256.Sum256(der)] {
				out = append(out, der)
			}
		}
	}
	return out
}

// certificates lists a store's certificates; none when it cannot be opened.
func (s store) certificates() [][]byte {
	name, err := windows.UTF16PtrFromString(s.name)
	if err != nil {
		return nil
	}
	flags := s.location | windows.CERT_STORE_READONLY_FLAG | windows.CERT_STORE_OPEN_EXISTING_FLAG
	handle, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0, flags, uintptr(unsafe.Pointer(name)))
	if err != nil {
		return nil
	}
	defer windows.CertCloseStore(handle, 0)
	var out [][]byte
	var ctx *windows.CertContext
	for {
		// Each call frees the context it is given; the last one returns none.
		ctx, _ = windows.CertEnumCertificatesInStore(handle, ctx)
		if ctx == nil {
			return out
		}
		if ctx.EncodedCert != nil && ctx.Length > 0 {
			out = append(out, bytes.Clone(unsafe.Slice(ctx.EncodedCert, ctx.Length)))
		}
	}
}
