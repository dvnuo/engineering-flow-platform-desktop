//go:build darwin

package secret

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// On a Mac the app's data is sealed with a key of its own, and the key is
// kept in the keychain of the signed-in user: another account on this Mac, or
// the file copied to another computer, cannot read it. The keychain is
// reached through the system's own `security` command, which is the program
// the keychain then lets read the item without asking.
const (
	keychainTool    = "/usr/bin/security"
	keychainService = "com.efp.spark"
	keychainAccount = "data-key"
)

var dataKey struct {
	sync.Mutex
	key []byte
}

// Seal encrypts data with the key the keychain keeps, making the key the
// first time.
func Seal(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	key, err := keyFromKeychain(true)
	if err != nil {
		return nil, err
	}
	return sealWith(key, data)
}

// Unseal opens what Seal sealed, with the key the keychain keeps.
func Unseal(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	key, err := keyFromKeychain(false)
	if err != nil {
		return nil, err
	}
	return unsealWith(key, data)
}

// keyFromKeychain returns the key, making and storing one when there is none
// yet and create says so. It is read once for each run of the app.
func keyFromKeychain(create bool) ([]byte, error) {
	dataKey.Lock()
	defer dataKey.Unlock()
	if dataKey.key != nil {
		return dataKey.key, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stored, found, err := readKeychain(ctx)
	if err != nil {
		return nil, err
	}
	if found {
		key, err := hex.DecodeString(stored)
		if err != nil || len(key) != 32 {
			return nil, errors.New("the keychain item of Spark is not a key this app made")
		}
		dataKey.key = key
		return key, nil
	}
	if !create {
		return nil, errors.New("the keychain holds no key of Spark")
	}
	key := make32()
	if key == nil {
		return nil, errors.New("this Mac gave no random bytes for a key")
	}
	if err := writeKeychain(ctx, hex.EncodeToString(key)); err != nil {
		return nil, err
	}
	// Only a key that can be read back is used: data sealed with one that was
	// not kept could never be opened again.
	if again, found, err := readKeychain(ctx); err != nil || !found || again != hex.EncodeToString(key) {
		return nil, errors.New("the key could not be kept in the keychain")
	}
	dataKey.key = key
	return key, nil
}

func make32() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil
	}
	return key
}

// readKeychain returns the stored key as text; found is false when the
// keychain has no such item.
func readKeychain(ctx context.Context) (string, bool, error) {
	out, err := exec.CommandContext(ctx, keychainTool, "find-generic-password", "-s", keychainService, "-a", keychainAccount, "-w").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 44 { // the item could not be found
			return "", false, nil
		}
		return "", false, fmt.Errorf("the keychain could not be read: %w", err)
	}
	return strings.TrimSpace(string(out)), true, nil
}

// writeKeychain stores the key. The command is given on standard input, to
// `security -i`, and not as arguments: the arguments of a running program can
// be seen by every account of the computer.
func writeKeychain(ctx context.Context, key string) error {
	cmd := exec.CommandContext(ctx, keychainTool, "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s " + keychainService + " -a " + keychainAccount + " -w " + key + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the key could not be kept in the keychain: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
