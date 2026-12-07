package usage

import (
	"crypto/sha256"
	"fmt"
	"os/user"
	"regexp"
	"strings"
)

// The installation's id names one person's Spark on one computer to the
// Portal, which counts each installation as one person. It is made from the
// computer's own id and the account Spark runs under, hashed so that neither
// can be read from it, so it stays the same when Spark is installed again or
// its folder is emptied, and two accounts on one computer are two people.
// Where either cannot be read it is random, made once and kept in usage.json.
// Windows copies cloned without sysprep share a MachineGuid: one local
// account on all of them is one person.

// machine gives the computer's own id ("" when it cannot be read) and the
// account's; tests replace it.
var machine = func() (computer, account string) { return machineID(), accountID() }

// accountID is the account Spark runs under: its SID on Windows, its uid on a Mac.
func accountID() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Uid
}

// derivedInstallation is the id of this computer and account: a UUID
// (version 8, RFC 9562) of their SHA-256; "" without either, as the
// computer's alone would make every account on it one person.
func derivedInstallation(computer, account string) string {
	computer, account = strings.ToLower(strings.TrimSpace(computer)), strings.TrimSpace(account)
	if computer == "" || account == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("spark-installation\x00" + computer + "\x00" + account))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ioregUUID finds a Mac's own id in what `ioreg -rd1 -c IOPlatformExpertDevice` prints.
var ioregUUID = regexp.MustCompile(`"IOPlatformUUID"\s*=\s*"([0-9A-Fa-f-]{36})"`)

func platformUUID(ioreg string) string {
	if m := ioregUUID.FindStringSubmatch(ioreg); m != nil {
		return m[1]
	}
	return ""
}
