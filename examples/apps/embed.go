// Package exampleapps holds the example Spark apps, for the stand-in Portal
// of the demo and the tests to serve as the real Portal would
// (docs/APPS.md tells how to write one).
package exampleapps

import (
	"embed"
	"io/fs"
)

//go:embed hello test-evidence
var files embed.FS

// Hello is the example app of docs/APPS.md: storage, a folder, a Jira issue.
func Hello() fs.FS { return sub("hello") }

// TestEvidence is the test evidence app: a phone's screenshots stitched and
// uploaded to each case of a Zephyr cycle or a Confluence table.
func TestEvidence() fs.FS { return sub("test-evidence") }

func sub(dir string) fs.FS {
	s, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return s
}
