package secret

import (
	"bytes"
	"testing"
)

// On a Mac the app's data is sealed with a key the keychain keeps; the
// sealing itself is the same anywhere.
func TestWhatIsSealedWithAKeyOpensOnlyWithThatKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	secret := []byte(`{"token":"made up"}`)
	sealed, err := sealWith(key, secret)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("made up")) {
		t.Fatal("what was sealed can be read as it is")
	}
	again, _ := sealWith(key, secret)
	if bytes.Equal(sealed, again) {
		t.Fatal("sealing the same data twice gave the same bytes")
	}
	if opened, err := unsealWith(key, sealed); err != nil || !bytes.Equal(opened, secret) {
		t.Fatalf("opened as %q, %v", opened, err)
	}

	other := bytes.Repeat([]byte{8}, 32)
	if _, err := unsealWith(other, sealed); err == nil {
		t.Error("another key opened it")
	}
	changed := append([]byte(nil), sealed...)
	changed[len(changed)-1] ^= 1
	if _, err := unsealWith(key, changed); err == nil {
		t.Error("data that was changed was opened")
	}
	for name, data := range map[string][]byte{"plain text": secret, "cut short": sealed[:10], "another mark": append([]byte("XXXXX"), sealed[5:]...)} {
		if _, err := unsealWith(key, data); err == nil {
			t.Errorf("%s was opened", name)
		}
	}
	if _, err := sealWith(key[:16], secret); err == nil {
		t.Error("a key of the wrong length sealed something")
	}
	if sealed, err := sealWith(key, nil); sealed != nil || err != nil {
		t.Errorf("nothing sealed as %q, %v", sealed, err)
	}
	if opened, err := unsealWith(key, nil); opened != nil || err != nil {
		t.Errorf("nothing opened as %q, %v", opened, err)
	}
}
