// Package scripts embeds the installers so every Servera installation can serve them: /install.sh
// (the join command for new nodes points there) and /cli/install.sh (the CLI, for people and agents).
package scripts

import _ "embed"

//go:embed install.sh
var Installer []byte

// CLIInstaller installs the servera CLI; the server fills in its version and address and serves
// it at /cli/install.sh.
//
//go:embed install-cli.sh
var CLIInstaller []byte
