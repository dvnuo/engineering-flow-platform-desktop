// Package docs holds the guide Spark gives an assistant that writes an app.
package docs

import _ "embed"

// AppsGuide is docs/APPS.md: how to write a Spark app.
//
//go:embed APPS.md
var AppsGuide []byte
