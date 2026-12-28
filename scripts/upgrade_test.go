package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// standInDocker answers upgrade.sh as Docker would on an installation of the previous release, and
// notes what it changes. The edge has the names of that release until the agent has been replaced and
// it was asked twice more.
const standInDocker = `#!/usr/bin/env bash
note() { echo "$*" >>"$STATE/did"; }
case "$1 $2" in
  "compose --project-directory")
    shift 7
    case $1 in
      config) [ "$2 $3" != "--hash servera-buildkit" ] || echo "$3 $BUILDER"
        [ "$2" = --hash ] || printf 'services:\n  servera-db:\n    image: postgres:18\n' ;;
      up) note "$* agent=$(sed -n 's/^SERVERA_AGENT_IMAGE=//p' "$STATE/.env")"
        case $* in *servera-agent*) echo 2 >"$STATE/polls" ;; *servera-db*) ;; *) echo "server 2026-12-23T10:00:09.5Z" >"$STATE/run" ;; esac ;;
      stop) note "$*" ;;
    esac ;;
  "stop servera-agent") note "$*"; [ "$DROPPED" != 1 ] || kill -HUP $PPID ;;
  "image inspect")
    case $* in *image.version*) case $* in *:v2) echo v2 ;; *) echo v1 ;; esac ;; *.Id*) echo "id-${!#}" ;; esac ;;
  "inspect -f")
    case $3 in
      *Aliases*) printf '%s\n' "/servera-edge servera-env-1/servera-storage" "/srv-web-1 servera-env-1/web" "$SERVICE" ;;
      *StartedAt*) cat "$STATE/run" 2>/dev/null || echo "server 2026-12-23T09:00:00Z" ;;
      *Config.Env*) printf 'A=b\n%s\n' "$AGENT_ENV" ;;
      *State.Running*) echo true ;;
      *Destination*) echo servera_servera-db ;;
      *) echo running ;;
    esac ;;
  "ps -aq") echo one two ;;
  "run --rm") case $* in *PG_MAJOR*echo*|*'echo "$PG_MAJOR"'*) echo 18 ;; *) cat >/dev/null </dev/null ;; esac ;;
  "logs --since") echo "$3" >>"$STATE/since"; echo '"connected to control plane"' ;;
  "exec servera-edge")
    n=$(cat "$STATE/polls" 2>/dev/null || echo 99)
    [ "$n" = 99 ] && [ -n "$AGENT_ENV" ] && exit 1
    [ "$n" = 0 ] && { note "edge has its new configuration"; exit 1; }
    [ "$n" = 99 ] || echo $((n - 1)) >"$STATE/polls" ;;
  "exec servera-db")
    [ "$DROPPED" != back ] || case $* in *dropdb*) note "dropped"; kill -HUP $PPID ;; esac
    case $* in *PG_MAJOR*) echo "$PG" ;; *string_agg*) echo "'d1','d2'" ;; *"UPDATE deployments"*"IN ('d1','d2')"*) note "deploys start over" ;; *pg_dump*) echo dump ;; *table_schema*) echo "public.nodes 1" ;; esac ;;
  "exec -i") cat >/dev/null ;;
esac
exit 0
`

// upgrade runs upgrade.sh on a stand-in for an installation of v1 whose database is PostgreSQL pg.
// Servera says it runs healthy. agentEnv is a variable its agent has. It returns what was changed, in
// order, what was said, and the .env, which has the given lines besides the images.
func upgrade(t *testing.T, pg, healthy, service, agentEnv string, lines ...string) (did []string, said, env string, err error) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("docker", standInDocker, 0o755)
	write("curl", "#!/bin/sh\necho '{\"version\":\""+healthy+"\"}'\n", 0o755)
	write("compose.yaml", "", 0o644)
	write(".env", strings.Join(append(lines, "SERVERA_SERVER_IMAGE=x-server:v1", "SERVERA_AGENT_IMAGE=x-agent:v1", ""), "\n"), 0o600)
	server, agent := "x-server:v2", "x-agent:v2"
	if len(lines) > 0 {
		server, agent = "registry.example:5000/o/servera-server:v2", "registry.example:5000/o/servera-agent:v2"
	}
	cmd := exec.Command("bash", "upgrade.sh", "--dir", dir, "--backup-dir", filepath.Join(dir, "backups"), "--no-pull", "--keep-stack",
		"--timeout", "1", "--server-image", server, "--agent-image", agent)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "STATE="+dir, "PG="+pg, "SERVICE="+service, "AGENT_ENV="+agentEnv, "SERVERA_UPGRADE_LOCKED=1")
	out, err := cmd.CombinedOutput()
	b, _ := os.ReadFile(filepath.Join(dir, "did"))
	e, _ := os.ReadFile(filepath.Join(dir, ".env"))
	since, _ := os.ReadFile(filepath.Join(dir, "since"))
	if healthy == "v2" && string(since) != "2026-12-23T10:00:09.5Z\n" {
		t.Errorf("connections of the agent count from %q, not from the start of the new control plane", since)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n"), string(out), string(e), err
}

// The agent and the edge of this server go over to the new version before the control plane stops: the
// previous release's took any container of its name for it (ADR 0117).
func TestUpgradeReplacesTheAgentFirst(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	agentFirst := []string{"up -d --no-deps servera-agent agent=x-agent:v2", "edge has its new configuration"}

	did, said, env, err := upgrade(t, "18", "v2", "/srv-app-1 servera-env-1/app", "")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if want := append(slices.Clone(agentFirst), "up -d --remove-orphans agent=x-agent:v2", "deploys start over"); !slices.Equal(did, want) {
		t.Errorf("did %q, want %q\n%s", did, want, said)
	}
	if !strings.Contains(env, "x-server:v2") || strings.Contains(said, "has a name of Servera's own") {
		t.Errorf("%s\n%s", env, said)
	}

	// The next one finds an agent that knows, and stops it no earlier than the control plane.
	did, said, env, err = upgrade(t, "18", "v2", "", "SERVERA_UPGRADE_REGISTRY=")
	if want := []string{"up -d --remove-orphans agent=x-agent:v2"}; err != nil || !slices.Equal(did, want) || !strings.Contains(env, "SERVERA_AGENT_IMAGE=x-agent:v2") {
		t.Errorf("from a release that knows: did %q, want %q (%v)\n%s", did, want, err, said)
	}

	did, said, _, err = upgrade(t, "17", "v2", "", "")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if want := append(slices.Clone(agentFirst), "stop servera-server"); len(did) < 3 || !slices.Equal(did[:3], want) {
		t.Errorf("with a newer database: did %q, want %q first", did, want)
	}

	did, said, env, err = upgrade(t, "18", "v1", "", "")
	if err == nil || !strings.Contains(said, "rolled back to x-server:v1") {
		t.Errorf("a version that does not become healthy: %v\n%s", err, said)
	}
	if want := []string{"up -d --remove-orphans agent=x-agent:v1", "deploys start over"}; !slices.Equal(did[len(did)-2:], want) || !strings.Contains(env, "SERVERA_AGENT_IMAGE=x-agent:v1") {
		t.Errorf("went back with %q\n%s", did, env)
	}
}

// A new builder: the agent stops first, so that a build under way starts over instead of failing. A connection that
// drops just then leaves the server with the version it had, and its agent running.
func TestUpgradeStopsTheAgentBeforeTheBuilder(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	t.Setenv("BUILDER", "another")
	did, said, _, err := upgrade(t, "18", "v2", "", "SERVERA_UPGRADE_REGISTRY=")
	if want := []string{"stop servera-agent", "up -d --remove-orphans agent=x-agent:v2"}; err != nil || !slices.Equal(did, want) {
		t.Errorf("did %q, want %q (%v)\n%s", did, want, err, said)
	}
	t.Setenv("DROPPED", "1")
	did, said, env, err := upgrade(t, "18", "v1", "", "SERVERA_UPGRADE_REGISTRY=")
	if err == nil || !slices.Contains(did, "up -d --remove-orphans agent=x-agent:v1") || slices.Contains(did, "up -d --remove-orphans agent=x-agent:v2") || !strings.Contains(env, "SERVERA_AGENT_IMAGE=x-agent:v1") {
		t.Errorf("after a dropped connection: did %q (%v)\n%s", did, err, said)
	}
	// Also one that drops while it goes back already.
	t.Setenv("DROPPED", "back")
	did, said, env, err = upgrade(t, "18", "v1", "", "SERVERA_UPGRADE_REGISTRY=")
	if err == nil || !strings.Contains(said, "rolled back to x-server:v1") || !slices.Contains(did, "dropped") || !slices.Contains(did, "up -d --remove-orphans agent=x-agent:v1") || !strings.Contains(env, "SERVERA_AGENT_IMAGE=x-agent:v1") {
		t.Errorf("dropped while going back: did %q (%v)\n%s", did, err, said)
	}
}

func TestUpgradeNamesAServiceCalledLikeServera(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	_, said, _, err := upgrade(t, "18", "v2", "/srv-servera-server-1 servera-env-1/x servera-env-1/servera-server", "")
	if err != nil || !strings.Contains(said, "own containers (srv-servera-server-1)") {
		t.Errorf("%v\n%s", err, said)
	}
	guide, err := os.ReadFile("../docs/guides/upgrading.md")
	if err != nil || !strings.Contains(string(guide), "# A service with one of Servera's names") {
		t.Errorf("the guide has no such part: %v", err)
	}
}

// An installation built from source that moves to a published version finds the images of new databases
// and functions, and the edge, where that version is: nothing builds them on its servers any more. One
// that goes back looks for them on its servers again.
func TestUpgradeFromSourceToTheRegistry(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	built := []string{"SERVERA_POSTGRES_IMAGE='servera/postgres:<major>-<version>'", "SERVERA_FUNCTION_IMAGE='servera/function-<runtime>:<version>'", "SERVERA_EDGE_IMAGE=servera/edge:2.11.9-4"}
	_, said, env, err := upgrade(t, "18", "v2", "", "SERVERA_UPGRADE_REGISTRY=", built...)
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	for _, want := range []string{"SERVERA_POSTGRES_IMAGE='registry.example:5000/o/servera-postgres:<major>-<version>'\n", "SERVERA_FUNCTION_IMAGE='registry.example:5000/o/servera-function-<runtime>:<version>'\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("no %q in\n%s", want, env)
		}
	}
	if strings.Contains(env, "SERVERA_EDGE_IMAGE") {
		t.Errorf("the edge is still the one built here:\n%s", env)
	}

	_, said, env, err = upgrade(t, "18", "v1", "", "SERVERA_UPGRADE_REGISTRY=", built...)
	if err == nil || !strings.Contains(said, "rolled back to x-server:v1") {
		t.Errorf("a version that does not become healthy: %v\n%s", err, said)
	}
	for _, want := range built {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("went back without %q:\n%s", want, env)
		}
	}

	// Somebody's own images stay theirs.
	own := "SERVERA_POSTGRES_IMAGE=registry.example/team/postgres:<major>"
	if _, said, env, err = upgrade(t, "18", "v2", "", "SERVERA_UPGRADE_REGISTRY=", own); err != nil || !strings.Contains(env, own+"\n") {
		t.Errorf("%v\n%s\n%s", err, said, env)
	}
}
