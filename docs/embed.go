// Package docs embeds the Markdown documentation so the CLI (`servera docs`) and the MCP
// server (search-docs / fetch-docs) can serve it offline, matching the installed version.
package docs

import "embed"

// FS holds every Markdown document under docs/.
//
//go:embed *.md adr/*.md architecture/*.md guides/*.md research/*.md
var FS embed.FS
