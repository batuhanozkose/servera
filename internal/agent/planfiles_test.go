package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/railwayapp/railpack/core"
	rpapp "github.com/railwayapp/railpack/core/app"
)

// A variable may name a file above the app's folder, as in a repository of several apps, and none above the source.
func TestRailpackFilesStayInTheSource(t *testing.T) {
	data := t.TempDir()
	src := filepath.Join(data, "builds", "build-1")
	appDir := filepath.Join(src, "apps", "web")
	must(t, os.MkdirAll(appDir, 0o755))
	must(t, os.MkdirAll(filepath.Join(data, "mesh"), 0o755))
	const key = "yAnEXAMPLEkeyEXAMPLEkeyEXAMPLEkeyEXAMPLEkey"
	must(t, os.WriteFile(filepath.Join(data, "mesh", "private.key"), []byte(key+"="), 0o600))
	must(t, os.WriteFile(filepath.Join(src, "shared.json"), []byte(`{"deploy":{"startCommand":"ok"}}`), 0o644))
	must(t, os.WriteFile(filepath.Join(appDir, "index.html"), nil, 0o644))
	app, err := rpapp.NewApp(appDir)
	must(t, err)
	for v, ok := range map[string]bool{"../../shared.json": true, "../../../../mesh/private.key": false, " ../../../../mesh/private.key ": false, "../../../build-2/railpack.json": false, "../../../../../../../../../../../../../../../../dev/null": false} {
		env := map[string]string{"RAILPACK_CONFIG_FILE": v}
		// what Railpack itself would say
		raw, _ := core.GenerateBuildPlan(app, rpapp.NewEnvironment(&env), &core.GenerateBuildPlanOptions{})
		for _, l := range raw.Logs {
			if strings.Contains(l.Msg, key) {
				t.Logf("without the check, in the log: %s", l.Msg)
			}
		}
		if err := checkFiles(src, app, rpapp.NewEnvironment(&env)); (err == nil) != ok {
			t.Errorf("%q: %v, want ok %t", v, err, ok)
		}
	}
	env := map[string]string{"RAILPACK_SHELL_SCRIPT": "../../../x.sh"}
	if checkFiles(src, app, rpapp.NewEnvironment(&env)) == nil {
		t.Error("a script outside the source is taken")
	}
	if checkFiles(src, app, rpapp.NewEnvironment(nil)) != nil {
		t.Error("no variable is refused")
	}
}
