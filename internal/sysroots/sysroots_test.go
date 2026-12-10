package sysroots

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"runtime"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

type made struct {
	der  []byte
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// issue makes a certificate: signed by parent, or by itself when parent is nil.
func issue(t *testing.T, name string, ca bool, from, until time.Time, parent *made) made {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             from,
		NotAfter:              until,
		BasicConstraintsValid: true,
		IsCA:                  ca,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	signer, signerKey := template, key
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return made{der, cert, key}
}

func TestUsableKeepsAuthoritiesThatAreValidNowEachOnce(t *testing.T) {
	year := 365 * 24 * time.Hour
	root := issue(t, "Company Root CA", true, now.Add(-year), now.Add(year), nil)
	selfSigned := issue(t, "a certificate the member trusted on its own", false, now.Add(-year), now.Add(year), nil)
	expired := issue(t, "Expired Root", true, now.Add(-2*year), now.Add(-year), nil)
	early := issue(t, "Root of next year", true, now.Add(year), now.Add(2*year), nil)
	leaf := issue(t, "www.example.test", false, now.Add(-year), now.Add(year), &root)

	got := usable([][]byte{root.der, selfSigned.der, expired.der, early.der, leaf.der, []byte("not a certificate"), root.der}, now)
	if len(got) != 2 || string(got[0]) != string(root.der) || string(got[1]) != string(selfSigned.der) {
		names := []string{}
		for _, der := range got {
			c, _ := x509.ParseCertificate(der)
			names = append(names, c.Subject.CommonName)
		}
		t.Fatalf("kept %v", names)
	}
}

func TestRootsReadsThisComputersStores(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows always has roots to read here")
	}
	roots := Roots()
	if len(roots) == 0 {
		t.Fatal("no root in the certificate stores of this computer")
	}
	for _, der := range roots {
		if _, err := x509.ParseCertificate(der); err != nil {
			t.Fatal(err)
		}
	}
}
