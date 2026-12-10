package hosttools_test

import (
	"bytes"
	"context"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/hosttools"
)

func pemOf(der string) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(der)})
}

// bundleOf is the file a tool is handed as AWS_CA_BUNDLE, and what it holds.
func bundleOf(t *testing.T, d *desk) (string, []byte) {
	t.Helper()
	d.m.WaitCertificates()
	launch, err := d.m.Lookup("jira")
	if err != nil {
		t.Fatal(err)
	}
	file := env(launch, "AWS_CA_BUNDLE")
	if file == "" {
		return "", nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("the file the tools are handed: %v", err)
	}
	return file, data
}

func blocks(data []byte) int {
	count := 0
	for rest := data; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return count
		}
		count++
	}
}

func TestToolsTrustThePortalsAuthoritiesAndThisComputers(t *testing.T) {
	t.Setenv("AWS_CA_BUNDLE", "")
	d := newDesk(t)
	public := append(pemOf("the public authorities"), pemOf("the company's own")...)
	d.portal.SetCertificates(append([]byte("# a comment\n"), public...))
	d.signIn()
	d.switchOn("jira")

	file, data := bundleOf(t, d)
	if !strings.HasPrefix(file, filepath.Join(d.data, "tools", "certs")) {
		t.Fatalf("AWS_CA_BUNDLE = %q", file)
	}
	// The Portal's certificates first, as they came, without what is not one.
	if !bytes.HasPrefix(data, public) || bytes.Contains(data, []byte("# a comment")) {
		t.Fatalf("the file starts %q", data[:min(len(data), 200)])
	}
	if runtime.GOOS == "windows" && blocks(data) <= 2 {
		t.Fatalf("no authority of this computer's own in the file: %d certificates", blocks(data))
	}
	if d.portal.CertificateDownloads != 1 {
		t.Fatalf("the list was fetched %d times", d.portal.CertificateDownloads)
	}

	// Asking again fetches nothing that did not change and makes the same file.
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again, _ := bundleOf(t, d); again != file || d.portal.CertificateDownloads != 1 {
		t.Fatalf("after a refresh: %q, %d downloads", again, d.portal.CertificateDownloads)
	}

	// A restart hands the tools the file at once, before the Portal is asked.
	d.open()
	if again, _ := bundleOf(t, d); again != file {
		t.Fatalf("after a restart: %q", again)
	}

	// A new list replaces the file. The old one stays for a tool that is
	// still running, and goes at the change after.
	d.portal.SetCertificates(pemOf("the public authorities, a month later"))
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	newer, data := bundleOf(t, d)
	if newer == file || !bytes.HasPrefix(data, pemOf("the public authorities, a month later")) || bytes.Contains(data, []byte("company")) {
		t.Fatalf("after a new list: %q", newer)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the file a running tool may read went at once: %v", err)
	}
	d.portal.SetCertificates(pemOf("the public authorities, two months later"))
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	newest, _ := bundleOf(t, d)
	if _, err := os.Stat(file); !os.IsNotExist(err) || newest == newer {
		t.Fatalf("the oldest file is still there: %v", err)
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatalf("the last file went at once: %v", err)
	}

	// Many refreshes at once end with the newest list.
	for i := 0; i < 5; i++ {
		d.portal.SetCertificates(pemOf(fmt.Sprintf("list %d", i)))
		if err := d.m.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if _, data := bundleOf(t, d); !bytes.HasPrefix(data, pemOf("list 4")) {
		t.Fatalf("after five refreshes the file starts %q", data[:min(len(data), 80)])
	}

	// Signing out takes the file away.
	d.m.SignOut()
	d.m.WaitCertificates()
	if _, err := os.Stat(filepath.Join(d.data, "tools", "certs")); !os.IsNotExist(err) {
		t.Fatalf("the files outlived the sign-out: %v", err)
	}
}

func TestToolsKeepTheirOwnListsWithoutThePortalsOrTheMembersFile(t *testing.T) {
	t.Setenv("AWS_CA_BUNDLE", "")
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	if file, _ := bundleOf(t, d); file == "" {
		t.Fatal("no file from a Portal with a list")
	}

	// A Portal with no list: no file, and the tools trust their own lists again.
	d.portal.SetCertificates(nil)
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if file, _ := bundleOf(t, d); file != "" {
		t.Fatalf("AWS_CA_BUNDLE = %q from a Portal with no list", file)
	}
	if _, err := os.Stat(filepath.Join(d.data, "tools", "certs")); !os.IsNotExist(err) {
		t.Fatalf("the files stayed: %v", err)
	}

	// A list that does not match its checksum is not used.
	d.portal.SetCertificates(pemOf("the public authorities"))
	d.portal.Tamper = "certificates"
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if file, _ := bundleOf(t, d); file != "" {
		t.Fatalf("AWS_CA_BUNDLE = %q from a list that does not match", file)
	}
	d.portal.Tamper = ""

	// The member's own file wins.
	t.Setenv("AWS_CA_BUNDLE", `C:\certs\mine.pem`)
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.m.WaitCertificates()
	launch, err := d.m.Lookup("jira")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, pair := range launch.Env {
		if strings.HasPrefix(strings.ToUpper(pair), "AWS_CA_BUNDLE=") {
			found++
		}
	}
	if got := env(launch, "AWS_CA_BUNDLE"); got != `C:\certs\mine.pem` || found != 1 {
		t.Fatalf("AWS_CA_BUNDLE = %q (%d of them)", got, found)
	}
}

func TestTheFileHoldsThePortalsCertificatesThenTheComputersNotAmongThem(t *testing.T) {
	portal := append(append(pemOf("public"), "text between\n"...), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("never")})...)
	portal = append(portal, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Headers: map[string]string{"Note": "x"}, Bytes: []byte("company")})...)
	got := hosttools.ComposeBundle(portal, [][]byte{[]byte("company"), []byte("this computer's"), []byte("this computer's"), nil})
	want := append(append(pemOf("public"), pemOf("company")...), pemOf("this computer's")...)
	if !bytes.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if hosttools.ComposeBundle([]byte("no certificate"), [][]byte{[]byte("this computer's")}) != nil {
		t.Fatal("a file without the Portal's list")
	}
}

func TestTheComputersOwnRegionJoinsAWSsSignInAddresses(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", " AP-East-1 ")
	t.Setenv("AWS_REGION", "cn-north-1")
	hosts := []string{"https://adfs.example", "https://sts.amazonaws.com", "https://sts.ap-east-1.amazonaws.com"}
	got := hosttools.WithComputerSTS(hosts)
	want := []string{"https://adfs.example", "https://sts.amazonaws.com", "https://sts.ap-east-1.amazonaws.com", "https://sts.cn-north-1.amazonaws.com.cn"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v", got)
	}
	if got := hosttools.WithComputerSTS([]string{"https://jira.example"}); len(got) != 1 {
		t.Fatalf("a connector that does not sign in to AWS got %v", got)
	}
	t.Setenv("AWS_DEFAULT_REGION", "evil.example/x")
	t.Setenv("AWS_REGION", "")
	if got := hosttools.WithComputerSTS(hosts[:2]); len(got) != 2 {
		t.Fatalf("an address from a name that is no region: %v", got)
	}
}
