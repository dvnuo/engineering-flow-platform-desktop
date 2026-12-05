package version

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

func TestTheExecutableSaysTheSameVersion(t *testing.T) {
	if !regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){1,3}$`).MatchString(Number) {
		t.Fatalf("%q is not a version the EFP Portal and the app compare", Number)
	}
	data, err := os.ReadFile("../../wails.json")
	if err != nil {
		t.Fatal(err)
	}
	var project struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(data, &project); err != nil {
		t.Fatal(err)
	}
	if project.Info.ProductVersion != Number {
		t.Fatalf("wails.json says %q, internal/version says %q", project.Info.ProductVersion, Number)
	}
}
