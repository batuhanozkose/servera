package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/railwayapp/railpack/core"
	rpapp "github.com/railwayapp/railpack/core/app"
	"github.com/railwayapp/railpack/core/mise"
)

// commandInName is a package name whose options make mise run a command when it looks for versions.
func commandInName(url, touch string) string {
	return `http:x[version_list_url="` + url + `",headers={X-A="{{ exec(command='touch ` + touch + `') }}"}]`
}

func TestPackageNames(t *testing.T) {
	for name, ok := range map[string]bool{
		"node": true, "npm:@biomejs/biome": true, "aqua:cli/cli": true, "pipx:black": true, "go:example.com/x_y/cmd": true, "github:a/b.c": true,
		commandInName("http://192.0.2.1/v", "/tmp/x"): false,
		"http:x[url=https://example.com]":             false,
		"{{ exec(command='id') }}":                    false,
		"--cd":                                        false,
		"node\nx":                                     false,
		"":                                            false,
	} {
		dir := t.TempDir()
		raw, err := json.Marshal(map[string]any{"packages": map[string]string{name: "latest"}})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, "railpack.json"), raw, 0o644))
		app, err := rpapp.NewApp(dir)
		must(t, err)
		if err := checkPackages(app, rpapp.NewEnvironment(nil), &core.GenerateBuildPlanOptions{}); (err == nil) != ok {
			t.Errorf("%q in railpack.json: %v, want ok %t", name, err, ok)
		}
	}

	app, err := rpapp.NewApp(t.TempDir())
	must(t, err)
	for packages, ok := range map[string]bool{"node@22 npm:prettier@3": true, "http:x[version_list_url=http://192.0.2.1/]@1": false} {
		env := map[string]string{"RAILPACK_PACKAGES": packages}
		if err := checkPackages(app, rpapp.NewEnvironment(&env), &core.GenerateBuildPlanOptions{}); (err == nil) != ok {
			t.Errorf("RAILPACK_PACKAGES=%q: %v, want ok %t", packages, err, ok)
		}
	}
}

// A name that got past the check still runs nothing: mise is in safe mode whenever Railpack calls it.
func TestMiseIsConfined(t *testing.T) {
	versions := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("1.0.0\n")) }))
	defer versions.Close()
	installDir, home := filepath.Join(t.TempDir(), "mise"), miseHome
	// What a former version left there is the real mise: it is replaced.
	must(t, os.MkdirAll(installDir, 0o755))
	bin := filepath.Join(installDir, "mise-"+mise.Version)
	must(t, os.WriteFile(bin, []byte("the real one"), 0o755))
	for range 2 { // again, with everything in place
		must(t, confineMise(installDir, home))
	}

	ran := filepath.Join(t.TempDir(), "ran")
	m, err := mise.New(installDir)
	must(t, err)
	if v, err := m.GetLatestVersion(commandInName(versions.URL, ran), "latest"); err == nil || !strings.Contains(err.Error(), "safe") {
		t.Errorf("mise took a command in a name: %q, %v", v, err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the command ran")
	}

	// The same without safe mode runs it: this test would notice a mise that takes names another way.
	cmd := exec.Command(filepath.Join(home, "mise-"+mise.Version), "latest", commandInName(versions.URL, ran)+"@latest")
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "MISE_NO_CONFIG=1", "MISE_PARANOID=1"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mise without safe mode: %v\n%s", err, out)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Error("the name runs no command even without safe mode: the test shows nothing")
	}

	if v, err := m.GetLatestVersion("node", "22"); err != nil || !strings.HasPrefix(v, "22.") {
		t.Errorf("node 22 in safe mode: %q, %v", v, err)
	}
}
