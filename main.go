// Spark: a window on OpenCode agents that run in Lorica sandboxes. The app
// itself is internal/desktop; this file holds what has to be at the top of
// the module: the built page, and the Portal the pipeline names.
package main

import (
	"embed"
	"os"

	"engineering-flow-platform-spark/internal/desktop"
)

//go:embed all:frontend/dist
var assets embed.FS

// PortalURL is the EFP Portal this build talks to until the member names
// another in Settings. The pipeline sets it:
//
//	-ldflags "-X main.PortalURL=https://portal.example"
var PortalURL = ""

func main() {
	os.Exit(desktop.Main(desktop.Build{Page: assets, PortalURL: PortalURL}))
}
