package model

import "testing"

func TestParseCodeConfigJSONAndTOML(t *testing.T) {
	j := `{"$schema":"https://railway.com/railway.schema.json","build":{"builder":"NIXPACKS","buildCommand":"npm run build"},
	"deploy":{"startCommand":"node server.js","preDeployCommand":["npm run migrate","npm run seed"],"healthcheckPath":"/health",
	"restartPolicyType":"ALWAYS","numReplicas":3,"multiRegionConfig":{"us-west2":{"numReplicas":2}}}}`
	cc, err := ParseCodeConfig("railway.json", []byte(j))
	if err != nil {
		t.Fatal(err)
	}
	if cc.Build.Builder != BuilderRailpack || cc.Build.BuildCommand != "npm run build" {
		t.Fatalf("build: %+v", cc.Build)
	}
	d := DeployConfig{StartCommand: "old", Replicas: 1}
	changed := cc.ApplyDeploy(&d)
	if d.StartCommand != "node server.js" || d.PreDeployCommand != "npm run migrate && npm run seed" || d.RestartPolicy != RestartAlways || d.Replicas != 3 || d.HealthcheckPath != "/health" {
		t.Fatalf("deploy: %+v", d)
	}
	if len(changed) != 5 || len(cc.Deploy.Ignored) != 1 || cc.Deploy.Ignored[0] != "multiRegionConfig" {
		t.Fatalf("changed %v ignored %v", changed, cc.Deploy.Ignored)
	}

	tm := "[build]\nbuilder = \"DOCKERFILE\"\ndockerfilePath = \"deploy/Dockerfile\"\n\n[deploy]\ncronSchedule = \"*/5 * * * *\"\npreDeployCommand = \"./migrate\"\n"
	cc, err = ParseCodeConfig("railway.toml", []byte(tm))
	if err != nil {
		t.Fatal(err)
	}
	b, df, bc := cc.BuildOverrides("", "Dockerfile", "")
	if b != BuilderDockerfile || df != "deploy/Dockerfile" || bc != "" {
		t.Fatalf("overrides %s %s %s", b, df, bc)
	}
	d = DeployConfig{}
	cc.ApplyDeploy(&d)
	if d.CronSchedule != "*/5 * * * *" || d.PreDeployCommand != "./migrate" {
		t.Fatalf("toml deploy %+v", d)
	}
	if _, err := ParseCodeConfig("railway.json", []byte(`{"build":{"builder":"MAGIC"}}`)); err == nil {
		t.Fatal("unknown builder accepted")
	}
}
