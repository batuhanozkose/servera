// Package scripts embeds the installer so every Servera installation can serve it at
// /install.sh (the join command for new nodes points there).
package scripts

import _ "embed"

//go:embed install.sh
var Installer []byte
