//go:build darwin

package sysroots

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// read takes the certificates of the System keychain, where an administrator
// or the company's device management puts an authority every account on the
// Mac trusts, that the administrator's trust settings trust. A certificate
// that is only kept there is not taken. Apple's own roots are not read: the
// list Spark starts from has the public ones.
func read(ctx context.Context) [][]byte {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "spark-trust-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	settings := filepath.Join(dir, "admin.plist")
	if exec.CommandContext(ctx, "/usr/bin/security", "trust-settings-export", "-d", settings).Run() != nil {
		return nil // no administrator's settings: nothing of the company's to add
	}
	data, err := os.ReadFile(settings)
	if err != nil {
		return nil
	}
	trusted := adminTrusted(data)
	if len(trusted) == 0 {
		return nil
	}
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-certificate", "-a", "-p", "/Library/Keychains/System.keychain").Output()
	if err != nil {
		return nil
	}
	var ders [][]byte
	for rest := out; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return ders
		}
		sum := sha1.Sum(block.Bytes)
		if block.Type == "CERTIFICATE" && trusted[strings.ToUpper(hex.EncodeToString(sum[:]))] {
			ders = append(ders, block.Bytes)
		}
	}
}
