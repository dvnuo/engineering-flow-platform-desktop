// Package exampleapps holds the example Spark apps, for the stand-in Portal
// of the demo and the tests to serve as the real Portal would
// (docs/APPS.md tells how to write one).
package exampleapps

import (
	"embed"
	"io/fs"
)

//go:embed hello
var files embed.FS

// Hello is the example app of docs/APPS.md: storage, a folder, a Jira issue.
func Hello() fs.FS {
	sub, err := fs.Sub(files, "hello")
	if err != nil {
		panic(err)
	}
	return sub
}
