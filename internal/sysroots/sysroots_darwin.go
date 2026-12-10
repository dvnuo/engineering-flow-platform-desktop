//go:build darwin

package sysroots

import (
	"context"
	"encoding/pem"
	"os/exec"
	"time"
)

// read takes the System keychain, where an administrator or the company's
// device management puts an authority every account on the Mac trusts. Apple's
// own roots are not read: the list Spark starts from has the public ones.
func read() [][]byte {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
		if block.Type == "CERTIFICATE" {
			ders = append(ders, block.Bytes)
		}
	}
}
