package agent

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"github.com/railwayapp/railpack/core"
	rpapp "github.com/railwayapp/railpack/core/app"
	"github.com/railwayapp/railpack/core/logger"
	"github.com/railwayapp/railpack/core/mise"
)

// Railpack plans a build in this process, beside the Docker socket, and asks mise for the versions of
// the packages the source names. mise reads more than a name there: options in brackets, whose values
// are templates that may run a command. Two things keep the source from using them: mise always runs in
// its safe mode, which has no such templates, and a name with options is refused before it gets there.

// miseHome is where the mise that Railpack downloads is kept. Railpack itself runs what is at
// mise.InstallDir, which confineMise makes a script that turns safe mode on.
const miseHome = "/tmp/railpack/mise-unconfined"

var miseMu sync.Mutex

// confineMise puts a script in the place Railpack runs mise from, which runs the mise kept in home in safe
// mode. Railpack gives mise an environment of its own making, so a variable of this process would not
// reach it. It is checked before every plan: what is in /tmp can be cleaned away.
func confineMise(installDir, home string) error {
	miseMu.Lock()
	defer miseMu.Unlock()
	if _, err := mise.New(home); err != nil { // downloads it when it is not there
		return err
	}
	name := "mise-" + mise.Version
	script := []byte("#!/bin/sh\nexport MISE_SAFE=1\nexec '" + filepath.Join(home, name) + "' \"$@\"\n")
	at := filepath.Join(installDir, name)
	if has, err := os.ReadFile(at); err == nil && bytes.Equal(has, script) {
		return nil
	}
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(installDir, name+"-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(script)
	if err := errors.Join(err, tmp.Chmod(0o755), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), at)
}

// packageNameRe is the name of a package mise knows ("node", "npm:@scope/tool", "aqua:owner/repo"),
// without the options it would take in brackets.
var packageNameRe = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@:/._+-]*$`)

// checkPackages refuses a source whose railpack.json, or a service whose RAILPACK_PACKAGES, names a
// package by more than its name. A configuration that cannot be read is Railpack's to report: it reads
// the same one next, and names no package from it either.
func checkPackages(app *rpapp.App, env *rpapp.Environment, opts *core.GenerateBuildPlanOptions) error {
	cfg, err := core.GetConfig(app, env, opts, logger.NewLogger())
	if err != nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Packages)) {
		if !packageNameRe.MatchString(name) {
			return fmt.Errorf("%q is not the name of a package: options in brackets are not supported here", name)
		}
	}
	return nil
}

// checkFiles refuses a variable that names a file outside the source (srcDir, a repository's root, which may
// be above the app's folder): Railpack opens it as the agent, and its messages quote what is in it. Links
// that lead out of the source are gone by now (removeEscapingSymlinks), so the path says where it goes.
func checkFiles(srcDir string, app *rpapp.App, env *rpapp.Environment) error {
	for _, name := range []string{"CONFIG_FILE", "SHELL_SCRIPT"} {
		if v, variable := env.GetConfigVariable(name); v != "" && !within(srcDir, filepath.Join(app.Source, v)) {
			return fmt.Errorf("%s names a file outside the source", variable)
		}
	}
	return nil
}

// buildPlan is Railpack's plan for the source, made without letting the source run anything here or read
// what is not its own.
func buildPlan(srcDir string, app *rpapp.App, env *rpapp.Environment, opts *core.GenerateBuildPlanOptions) (*core.BuildResult, error) {
	if err := checkFiles(srcDir, app, env); err != nil { // first: the next one reads the configuration
		return nil, err
	}
	if err := checkPackages(app, env, opts); err != nil {
		return nil, err
	}
	if err := confineMise(mise.InstallDir, miseHome); err != nil {
		return nil, fmt.Errorf("prepare mise: %w", err)
	}
	return core.GenerateBuildPlan(app, env, opts)
}
