package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTS(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "servera.ts")
}

func TestEvalServeraTS(t *testing.T) {
	path := writeTS(t, map[string]string{
		"shared.ts": `export const region = (env: string) => env === "production" ? "eu" : "dev";`,
		"servera.ts": `
import { defineConfig, service, postgres, shared, secret } from "servera/config";
import { region } from "./shared";

export default defineConfig(({ environment }) => {
  const db = postgres({ backup: { schedule: "0 3 * * *", retentionDays: 30 }, tcpProxy: environment === "production" });
  const api = service("api", {
    source: { repo: "acme/api", branch: environment === "production" ? "main" : "develop" },
    deploy: { replicas: environment === "production" ? 3 : 1, healthcheckPath: "/health" },
    variables: { DATABASE_URL: db.ref("DATABASE_URL"), REGION: region(environment), LOG: shared("LOG_LEVEL"), STRIPE: secret("TEST_STRIPE_KEY") },
    domains: ["generated", { hostname: "api.example.com", port: 8080 }],
    volumes: ["/data"],
  });
  return { project: "shop", sharedVariables: { LOG_LEVEL: "info" }, services: [db, api] };
});`,
	})
	t.Setenv("TEST_STRIPE_KEY", "sk_test_123")
	doc, err := evalServeraTS(path, "production")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Project != "shop" || doc.Environment != "production" || doc.SharedVariables["LOG_LEVEL"] != "info" {
		t.Fatalf("doc header: %+v", doc)
	}
	db, api := doc.Services["Postgres"], doc.Services["api"]
	if db.Template != "postgres" || len(db.TCPProxies) != 1 || db.TCPProxies[0] != 5432 {
		t.Fatalf("db: %+v", db)
	}
	src := api.Config["source"].(map[string]any)
	if src["type"] != "repo" || src["branch"] != "main" || api.Config["deploy"].(map[string]any)["replicas"] != float64(3) {
		t.Fatalf("api config: %+v", api.Config)
	}
	v := api.Variables
	if v["DATABASE_URL"] != "${{Postgres.DATABASE_URL}}" || v["REGION"] != "eu" || v["LOG"] != "${{shared.LOG_LEVEL}}" || v["STRIPE"] != "sk_test_123" {
		t.Fatalf("variables: %+v", v)
	}
	if len(api.Domains) != 2 || !api.Domains[0].Generated || api.Domains[1].Hostname != "api.example.com" || api.Domains[1].Port != 8080 {
		t.Fatalf("domains: %+v", api.Domains)
	}

	staging, err := evalServeraTS(path, "staging")
	if err != nil {
		t.Fatal(err)
	}
	if staging.Services["api"].Config["source"].(map[string]any)["branch"] != "develop" || len(staging.Services["Postgres"].TCPProxies) != 0 {
		t.Fatalf("staging differs wrongly: %+v", staging.Services)
	}
}

func TestEvalServeraTSErrors(t *testing.T) {
	cases := map[string]string{
		"unknown option": `import { defineConfig, service } from "servera/config";
export default defineConfig({ project: "p", services: [service("a", { replica: 2 } as any)] });`,
		"missing secret": `import { defineConfig, service, secret } from "servera/config";
export default defineConfig({ project: "p", services: [service("a", { variables: { K: secret("SURELY_NOT_SET_42") } })] });`,
		"no file system": `import { readFileSync } from "fs";
export default { project: readFileSync("/etc/hostname", "utf8"), services: [] };`,
		"too slow": `while (true) {}
export default { project: "p", services: [] };`,
		"duplicate": `import { defineConfig, service } from "servera/config";
export default defineConfig({ project: "p", services: [service("a"), service("a")] });`,
		"syntax": `export default {`,
	}
	want := map[string]string{"unknown option": `unknown option "replica"`, "missing secret": "SURELY_NOT_SET_42", "no file system": "fs",
		"too slow": "longer than 5s", "duplicate": "defined twice", "syntax": "servera.ts"}
	for name, src := range cases {
		_, err := evalServeraTS(writeTS(t, map[string]string{"servera.ts": src}), "production")
		if err == nil || !strings.Contains(err.Error(), want[name]) {
			t.Errorf("%s: got %v, want error containing %q", name, err, want[name])
		}
	}
}

func TestGenerateServeraTSRoundTrip(t *testing.T) {
	doc := iacDoc{Project: "shop", Environment: "production", SharedVariables: map[string]string{"LOG_LEVEL": "info"},
		Services: map[string]iacService{
			"Postgres": {Template: "postgres", Config: map[string]any{"backup": map[string]any{"schedule": "0 3 * * *", "retentionDays": float64(30)}},
				Volumes: []string{"/var/lib/postgresql"}, TCPProxies: []int{5432}},
			"web-api": {Config: map[string]any{"source": map[string]any{"type": "repo", "repo": "acme/api", "branch": "main", "autoDeploy": true},
				"deploy": map[string]any{"replicas": float64(2)}},
				Variables: map[string]string{"DATABASE_URL": "${{Postgres.DATABASE_URL}}", "LOG": "${{shared.LOG_LEVEL}}", "MIXED": "x-${{Postgres.PGHOST}}", "Q": `a"b`},
				Domains:   []iacDomain{{Generated: true}, {Hostname: "api.example.com", Port: 8080}}},
			"class":    {Config: map[string]any{"source": map[string]any{"type": "image", "image": "nginx:1.27"}}},
			"uploaded": {Config: map[string]any{"deploy": map[string]any{"replicas": float64(1)}}},
		}}
	src := generateServeraTS(doc)
	if out := os.Getenv("SERVERA_DUMP_TS"); out != "" { // for type-checking with tsc
		_ = os.WriteFile(out, []byte(src), 0o644)
	}
	for _, want := range []string{`postgresService.ref("DATABASE_URL")`, `shared("LOG_LEVEL")`, `tcpProxy: true`, `"generated"`, `const classService = service("class"`} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code lacks %s:\n%s", want, src)
		}
	}
	got, err := evalServeraTS(writeTS(t, map[string]string{"servera.ts": src}), "production")
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	a, _ := json.Marshal(normalize(doc))
	b, _ := json.Marshal(normalize(got))
	if string(a) != string(b) {
		t.Fatalf("round trip differs:\nwant %s\ngot  %s\n%s", a, b, src)
	}
}

// A Postgres database's version and extensions (ADR 0027): the version goes with its creation, the
// extensions into its configuration, sorted; they are refused on other services.
func TestServeraTSPostgresExtensions(t *testing.T) {
	path := writeTS(t, map[string]string{"servera.ts": `
import { defineConfig, postgres } from "servera/config";
export default defineConfig({ project: "shop", services: [postgres({ version: "17", extensions: ["vector", "pg_cron"] })] });`})
	doc, err := evalServeraTS(path, "production")
	if err != nil {
		t.Fatal(err)
	}
	db := doc.Services["Postgres"]
	exts, _ := json.Marshal(db.Config["database"])
	if db.Version != "17" || string(exts) != `{"extensions":["pg_cron","vector"]}` {
		t.Fatalf("db: version %q, database %s", db.Version, exts)
	}
	bad := writeTS(t, map[string]string{"servera.ts": `
import { defineConfig, redis } from "servera/config";
export default defineConfig({ project: "shop", services: [redis({ extensions: ["vector"] })] });`})
	if _, err := evalServeraTS(bad, "production"); err == nil || !strings.Contains(err.Error(), "extensions are for Postgres") {
		t.Fatalf("redis with extensions: %v", err)
	}
	cache := writeTS(t, map[string]string{"servera.ts": `
import { defineConfig, redis } from "servera/config";
export default defineConfig({ project: "shop", services: [redis({ version: "8" })] });`})
	if doc, err := evalServeraTS(cache, "production"); err != nil || doc.Services["Redis"].Version != "8" {
		t.Fatalf("redis with a version: %v", err)
	}
	old := writeTS(t, map[string]string{"servera.ts": `
import { defineConfig, redis } from "servera/config";
export default defineConfig({ project: "shop", services: [redis({ version: "7" })] });`})
	if _, err := evalServeraTS(old, "production"); err == nil || !strings.Contains(err.Error(), "choose 9, 8") {
		t.Fatalf("redis with an unknown version: %v", err)
	}
}
