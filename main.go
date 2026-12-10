// Spark: a window on OpenCode agents that run in Lorica sandboxes. The app
// itself is internal/desktop; this file holds what has to be at the top of
// the module: the built page, and what the pipeline names: the Portal and the
// main assistant's model.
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

// MainModel is the model a main assistant works with until the member picks
// another for it (desktop.MainModel): a model's id or its name without the
// provider, or several with commas between them. Left empty it is GPT-6.1
// Sol (desktop.DefaultMainModel); "none" is the platform's default. The
// pipeline sets it:
//
//	-ldflags "-X main.MainModel=google-vertex/gemini-3.7-pro"
var MainModel = ""

func main() {
	os.Exit(desktop.Main(desktop.Build{Page: assets, PortalURL: PortalURL, MainModel: MainModel}))
}
