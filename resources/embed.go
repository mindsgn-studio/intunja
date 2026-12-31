// Package resources embeds the app's brand assets for use in Go code.
package resources

import _ "embed"

// Logo is the Intunja logo SVG. MyGo parses it at runtime with ui.ParseSVG.
//
//go:embed logo.svg
var Logo []byte
