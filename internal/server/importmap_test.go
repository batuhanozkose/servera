package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/model"
)

// Railway builds with the Dockerfile named by RAILWAY_DOCKERFILE_PATH even when the service's
// builder setting says Railpack; the import has to do the same.
func TestMapRailwayServiceDockerfilePathVariable(t *testing.T) {
	var rs rwService
	raw := `{"source":{"repo":"o/r","branch":"main"},"build":{"builder":"RAILPACK"},
		"variables":{"RAILWAY_DOCKERFILE_PATH":{"value":"/deploy/relay/Dockerfile"}}}`
	if err := json.Unmarshal([]byte(raw), &rs); err != nil {
		t.Fatal(err)
	}
	sp := mapRailwayService("relay", rs)
	if sp.Config.Build.Builder != model.BuilderDockerfile || sp.Config.Build.DockerfilePath != "deploy/relay/Dockerfile" {
		t.Fatalf("build = %+v, want the Dockerfile from the variable", sp.Config.Build)
	}

	// An explicit Dockerfile path in the settings wins over the variable.
	raw = `{"source":{"repo":"o/r"},"build":{"builder":"DOCKERFILE","dockerfilePath":"Dockerfile.prod"},
		"variables":{"RAILWAY_DOCKERFILE_PATH":{"value":"other/Dockerfile"}}}`
	rs = rwService{}
	if err := json.Unmarshal([]byte(raw), &rs); err != nil {
		t.Fatal(err)
	}
	if sp := mapRailwayService("api", rs); sp.Config.Build.DockerfilePath != "Dockerfile.prod" {
		t.Fatalf("dockerfile = %q, want the setting", sp.Config.Build.DockerfilePath)
	}
}

// A Railway private name that differs from the service's slug becomes an alias, so apps that
// call "precious-elegance.railway.internal" still reach the service.
func TestMapRailwayServicePrivateNameAlias(t *testing.T) {
	var rs rwService
	raw := `{"source":{"repo":"o/r"},"networking":{"privateNetworkEndpoint":"precious-elegance"}}`
	if err := json.Unmarshal([]byte(raw), &rs); err != nil {
		t.Fatal(err)
	}
	sp := mapRailwayService("Kultur Turk - MCP", rs)
	if got := sp.Config.Networking.Aliases; len(got) != 1 || got[0] != "precious-elegance" {
		t.Fatalf("aliases = %v", got)
	}
	if err := sp.Config.Validate(); err != nil {
		t.Fatal(err)
	}
	want := []string{"kultur-turk-mcp", "kultur-turk-mcp.servera.internal", "kultur-turk-mcp.railway.internal",
		"precious-elegance", "precious-elegance.servera.internal", "precious-elegance.railway.internal"}
	if got := serviceAliases("kultur-turk-mcp", sp.Config.Networking.Aliases); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("serviceAliases = %v", got)
	}
}
