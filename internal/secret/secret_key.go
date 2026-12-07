// Package secret keeps what the app stores of the member readable by this
// account of this computer only: sealed with the Windows account (DPAPI) on
// Windows, and on a Mac with a key of its own that the login keychain keeps.
// Elsewhere it is stored as it is.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// sealedMark starts what sealWith writes, and is part of what it seals: data
// sealed for anything else with the same key is not one of these.
const sealedMark = "EFPD1"

// sealWith encrypts data with a key of 32 bytes (AES-256-GCM). A Mac keeps
// that key in the member's keychain (secret_darwin.go); the file on disk is
// worth nothing without it.
func sealWith(key, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	gcm, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte(sealedMark), nonce...)
	return gcm.Seal(out, nonce, data, []byte(sealedMark)), nil
}

func unsealWith(key, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	gcm, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	head := len(sealedMark) + gcm.NonceSize()
	if len(data) < head || string(data[:len(sealedMark)]) != sealedMark {
		return nil, errors.New("not something this app sealed")
	}
	return gcm.Open(nil, data[len(sealedMark):head], data[head:], []byte(sealedMark))
}

func gcmFor(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("the key that seals the app's data is not one it made")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
