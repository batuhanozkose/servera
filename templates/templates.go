// Package templates is Servera's catalog of templates (ADR 0040): one directory per app, with
// compose.yaml (an ordinary Compose file, with x-servera for what Compose cannot say) and icon.svg.
// The control plane embeds them; templates/README.md says how to write one.
package templates

import "embed"

// Files holds every template's compose.yaml and icon.svg, by <key>/<file>.
//
//go:embed */compose.yaml */icon.svg
var Files embed.FS
