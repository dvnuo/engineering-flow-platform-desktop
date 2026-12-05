package platform

import "testing"

func TestWindowsNamesAndAddressesAreWhatTheyWere(t *testing.T) {
	for _, name := range []string{"", Windows, "windows-arm64"} {
		if !IsWindows(name) || IsMac(name) {
			t.Errorf("%q should be Windows", name)
		}
		if got := WithQuery("/api/desktop/profile", name); got != "/api/desktop/profile" {
			t.Errorf("%q: the address became %s", name, got)
		}
		if Executable("jira", name) != "jira.exe" || AppFile(name) != "efp-desktop.exe" || StatementFile(name) != "efp-desktop.release.json" {
			t.Errorf("%q: %s, %s, %s", name, Executable("jira", name), AppFile(name), StatementFile(name))
		}
	}
}

func TestAMacSaysWhichItIsAndItsFilesCarryItsName(t *testing.T) {
	if IsWindows(Mac) || !IsMac(Mac) {
		t.Fatal("darwin-arm64 should be a Mac")
	}
	if got := WithQuery("/api/desktop/profile", Mac); got != "/api/desktop/profile?platform=darwin-arm64" {
		t.Errorf("the address is %s", got)
	}
	if got := WithQuery("/api/desktop/tools/jira?x=1", Mac); got != "/api/desktop/tools/jira?x=1&platform=darwin-arm64" {
		t.Errorf("the address is %s", got)
	}
	if Executable("jira", Mac) != "jira" {
		t.Errorf("a Mac's program is named %s", Executable("jira", Mac))
	}
	if AppFile(Mac) != "efp-desktop-darwin-arm64.zip" || StatementFile(Mac) != "efp-desktop-darwin-arm64.release.json" {
		t.Errorf("a Mac's release is %s with %s", AppFile(Mac), StatementFile(Mac))
	}
}

func TestAMacAppFindsProgramsWhereATerminalDoes(t *testing.T) {
	// What an app started from the Dock is given.
	got := SearchPath("/usr/bin:/bin:/usr/sbin:/sbin", "/Users/someone")
	if got != "/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin:/Users/someone/.local/bin:/Users/someone/bin" {
		t.Errorf("from the Dock: %s", got)
	}
	// Started from a terminal, the member's own order stays, and nothing is named twice.
	got = SearchPath("/usr/local/bin:/custom:/usr/bin::/custom", "")
	if got != "/usr/local/bin:/custom:/usr/bin:/opt/homebrew/bin" {
		t.Errorf("from a terminal: %s", got)
	}
	if got := SearchPath("", ""); got != "/opt/homebrew/bin:/usr/local/bin" {
		t.Errorf("with nothing given: %s", got)
	}
}

func TestEachPlatformShowsAFolderWithItsOwnProgram(t *testing.T) {
	for name, want := range map[string]string{"": "explorer.exe", Windows: "explorer.exe", Mac: "/usr/bin/open", "linux-amd64": "xdg-open"} {
		if got := FileManager(name); len(got) != 1 || got[0] != want {
			t.Errorf("FileManager(%q) = %v", name, got)
		}
	}
}
