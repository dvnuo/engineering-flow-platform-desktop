// Package exampleapps holds the example Spark apps, for the stand-in Portal
// of the demo and the tests to serve as the real Portal would
// (docs/APPS.md tells how to write one).
package exampleapps

import (
	"embed"
	"io/fs"
)

//go:embed hello phone-screenshots stitch-and-compress upload-evidence asg-refresh-check
var files embed.FS

// Hello is the example app of docs/APPS.md: storage, a folder, a Jira issue.
func Hello() fs.FS { return sub("hello") }

// PhoneScreenshots is the first of the three test evidence apps: a phone's
// screenshots copied into an evidence folder and sorted into case folders.
func PhoneScreenshots() fs.FS { return sub("phone-screenshots") }

// StitchAndCompress is the second: a case folder's pictures stitched, its
// recordings compressed, its files zipped and renamed.
func StitchAndCompress() fs.FS { return sub("stitch-and-compress") }

// UploadEvidence is the third: each case folder's files reviewed and uploaded
// to its case in a Zephyr cycle or a Confluence table.
func UploadEvidence() fs.FS { return sub("upload-evidence") }

// AsgRefreshCheck watches the instance refresh of Auto Scaling groups with
// the AWS connector, the app's own browser and an assistant, and writes a
// report to Confluence.
func AsgRefreshCheck() fs.FS { return sub("asg-refresh-check") }

func sub(dir string) fs.FS {
	s, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return s
}
