package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// CodeConfig is the per-service configuration a repository can carry in railway.json or
// railway.toml (Railway's config-as-code format). Values in the file override the service
// settings for deployments of that code, as on Railway. Unknown keys are ignored.
type CodeConfig struct {
	File   string     `json:"file"`
	Build  CodeBuild  `json:"build"`
	Deploy CodeDeploy `json:"deploy"`
}

type CodeBuild struct {
	Builder        string   `json:"builder,omitempty" toml:"builder"`
	BuildCommand   string   `json:"buildCommand,omitempty" toml:"buildCommand"`
	DockerfilePath string   `json:"dockerfilePath,omitempty" toml:"dockerfilePath"`
	WatchPatterns  []string `json:"watchPatterns,omitempty" toml:"watchPatterns"`
}

type CodeDeploy struct {
	StartCommand            string      `json:"startCommand,omitempty" toml:"startCommand"`
	PreDeployCommand        flexCommand `json:"preDeployCommand,omitempty" toml:"preDeployCommand"`
	HealthcheckPath         string      `json:"healthcheckPath,omitempty" toml:"healthcheckPath"`
	HealthcheckTimeout      int         `json:"healthcheckTimeout,omitempty" toml:"healthcheckTimeout"`
	RestartPolicyType       string      `json:"restartPolicyType,omitempty" toml:"restartPolicyType"`
	RestartPolicyMaxRetries int         `json:"restartPolicyMaxRetries,omitempty" toml:"restartPolicyMaxRetries"`
	NumReplicas             int         `json:"numReplicas,omitempty" toml:"numReplicas"`
	CronSchedule            string      `json:"cronSchedule,omitempty" toml:"cronSchedule"`
	DrainingSeconds         int         `json:"drainingSeconds,omitempty" toml:"drainingSeconds"`
	Ignored                 []string    `json:"ignored,omitempty" toml:"-"`
}

// flexCommand accepts a string or a list of strings (joined with " && ").
type flexCommand string

func (f *flexCommand) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexCommand(s)
		return nil
	}
	var l []string
	if err := json.Unmarshal(b, &l); err != nil {
		return errors.New("preDeployCommand must be a string or a list of strings")
	}
	*f = flexCommand(strings.Join(l, " && "))
	return nil
}

func (f *flexCommand) UnmarshalTOML(v any) error {
	switch t := v.(type) {
	case string:
		*f = flexCommand(t)
	case []any:
		parts := make([]string, 0, len(t))
		for _, p := range t {
			parts = append(parts, fmt.Sprint(p))
		}
		*f = flexCommand(strings.Join(parts, " && "))
	default:
		return errors.New("preDeployCommand must be a string or a list of strings")
	}
	return nil
}

// supported keys, to report the ones Servera ignores (e.g. multiRegionConfig).
var codeDeployKeys = map[string]bool{"startCommand": true, "preDeployCommand": true, "healthcheckPath": true, "healthcheckTimeout": true,
	"restartPolicyType": true, "restartPolicyMaxRetries": true, "numReplicas": true, "cronSchedule": true, "drainingSeconds": true}

// ReadCodeConfig looks for railway.json, then railway.toml, in dir. It returns nil when
// neither exists.
func ReadCodeConfig(dir string) (*CodeConfig, error) {
	for _, name := range []string{"railway.json", "railway.toml"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		cc, err := ParseCodeConfig(name, raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return cc, nil
	}
	return nil, nil
}

func ParseCodeConfig(name string, raw []byte) (*CodeConfig, error) {
	cc := &CodeConfig{File: name}
	var generic map[string]any
	if strings.HasSuffix(name, ".toml") {
		if _, err := toml.Decode(string(raw), cc); err != nil {
			return nil, err
		}
		_, _ = toml.Decode(string(raw), &generic)
	} else {
		if err := json.Unmarshal(raw, cc); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &generic)
	}
	if d, ok := generic["deploy"].(map[string]any); ok {
		for k := range d {
			if !codeDeployKeys[k] {
				cc.Deploy.Ignored = append(cc.Deploy.Ignored, k)
			}
		}
	}
	switch strings.ToUpper(cc.Build.Builder) {
	case "", "RAILPACK", "NIXPACKS", "HEROKU", "PAKETO":
		if cc.Build.Builder != "" {
			cc.Build.Builder = BuilderRailpack
		}
	case "DOCKERFILE":
		cc.Build.Builder = BuilderDockerfile
	default:
		return nil, fmt.Errorf("unknown builder %q", cc.Build.Builder)
	}
	return cc, nil
}

// BuildOverrides applies the build section to the given settings.
func (cc *CodeConfig) BuildOverrides(builder, dockerfile, buildCommand string) (string, string, string) {
	if cc.Build.Builder != "" {
		builder = cc.Build.Builder
	}
	if cc.Build.DockerfilePath != "" {
		dockerfile = cc.Build.DockerfilePath
		if cc.Build.Builder == "" {
			builder = BuilderDockerfile
		}
	}
	if cc.Build.BuildCommand != "" {
		buildCommand = cc.Build.BuildCommand
	}
	return builder, dockerfile, buildCommand
}

// ApplyDeploy overrides deploy settings with the file's values and lists what changed.
func (cc *CodeConfig) ApplyDeploy(d *DeployConfig) []string {
	var changed []string
	set := func(name string, ok bool, f func()) {
		if ok {
			f()
			changed = append(changed, name)
		}
	}
	c := cc.Deploy
	set("startCommand", c.StartCommand != "", func() { d.StartCommand = c.StartCommand })
	set("preDeployCommand", c.PreDeployCommand != "", func() { d.PreDeployCommand = string(c.PreDeployCommand) })
	set("healthcheckPath", c.HealthcheckPath != "", func() { d.HealthcheckPath = c.HealthcheckPath })
	set("healthcheckTimeout", c.HealthcheckTimeout > 0, func() { d.HealthcheckTimeout = c.HealthcheckTimeout })
	set("restartPolicyType", c.RestartPolicyType != "", func() {
		d.RestartPolicy = map[string]string{"ON_FAILURE": RestartOnFailure, "ALWAYS": RestartAlways, "NEVER": RestartNever}[strings.ToUpper(c.RestartPolicyType)]
	})
	set("restartPolicyMaxRetries", c.RestartPolicyMaxRetries > 0, func() { d.MaxRestarts = c.RestartPolicyMaxRetries })
	set("numReplicas", c.NumReplicas > 0, func() { d.Replicas = min(c.NumReplicas, 50) })
	set("cronSchedule", c.CronSchedule != "", func() { d.CronSchedule = c.CronSchedule })
	set("drainingSeconds", c.DrainingSeconds > 0, func() { d.DrainSeconds = c.DrainingSeconds })
	return changed
}
