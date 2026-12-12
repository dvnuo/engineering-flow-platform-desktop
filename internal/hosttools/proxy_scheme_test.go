package hosttools

import "testing"

// The saved password stays with the same proxy when only its scheme changes
// (https:// found to speak plain HTTP), and is left behind for another host.
func TestTheSavedPasswordStaysWhenOnlyTheSchemeChanges(t *testing.T) {
	pass := "pass" + "-w0rd-" + "long"
	saved := proxySetting{Mode: ProxyManual, Address: "https://proxy.example.com:3128", User: "member", Password: pass}
	got, err := saved.with(ProxyInput{Mode: ProxyManual, Address: "http://proxy.example.com:3128", User: "member"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Password != pass {
		t.Fatalf("the password was dropped when only the scheme changed: %q", got.Address)
	}
	got, err = saved.with(ProxyInput{Mode: ProxyManual, Address: "http://other.example.com:3128", User: "member"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Password != "" {
		t.Fatal("the password went with another proxy")
	}
}
