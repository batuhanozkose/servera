package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// The upgrader (ADR 0022). The dashboard's Upgrade button asks the agent on a node to start it: a
// one-off container of the new release's agent image that runs that release's upgrade.sh. It is
// neither the control plane nor the agent, so it keeps going while both restart, and it writes its
// progress to /var/lib/servera/upgrade, which the next agent reads back.

const (
	upgraderName     = "servera-upgrader"
	upgradeStateDir  = "/var/lib/servera/upgrade"
	upgradeLogTailKB = 16
)

// installDir is the installation's directory on the host (/opt/servera by default): the compose
// project directory the agent's own container was started from.
func (r *Runtime) installDir(ctx context.Context) (string, error) {
	for _, name := range []string{"servera-agent", hostname()} {
		if name == "" {
			continue
		}
		insp, err := r.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
		if err != nil || insp.Container.Config == nil {
			continue
		}
		if dir := insp.Container.Config.Labels["com.docker.compose.project.working_dir"]; dir != "" {
			return dir, nil
		}
	}
	return "", errors.New("this node's agent was not started by Servera's installer (no compose project directory): upgrade it with upgrade.sh")
}

// StartUpgrade starts the upgrader, unless one is running.
func (r *Runtime) StartUpgrade(ctx context.Context, req protocol.StartUpgradeRequest) error {
	if req.Version == "" || !strings.Contains(req.AgentImage, "@sha256:") || (!req.AgentOnly && !strings.Contains(req.ServerImage, "@sha256:")) {
		return errors.New("an upgrade needs a version and images pinned by digest")
	}
	dir, err := r.installDir(ctx)
	if err != nil {
		return err
	}
	if insp, err := r.docker.ContainerInspect(ctx, upgraderName, client.ContainerInspectOptions{}); err == nil {
		if insp.Container.State != nil && insp.Container.State.Running {
			return errors.New("an upgrade is already running")
		}
		// The previous upgrader's container: its result is in the status file.
		_, _ = r.docker.ContainerRemove(ctx, upgraderName, client.ContainerRemoveOptions{Force: true})
	}
	if err := r.ensureImage(ctx, req.AgentImage); err != nil {
		return fmt.Errorf("pull the upgrader: %w", err)
	}
	args := []string{"--dir", dir, "--version", req.Version, "--agent-image", req.AgentImage}
	if req.AgentOnly {
		args = append(args, "--agent-only")
	} else {
		args = append(args, "--server-image", req.ServerImage)
	}
	cfg := &container.Config{
		Image:      req.AgentImage,
		Entrypoint: []string{"bash", "/usr/local/share/servera/upgrader.sh"},
		Cmd:        args,
		Labels:     map[string]string{LabelManaged: "true", LabelKind: "upgrader"},
	}
	host := &container.HostConfig{
		// The host's network: upgrade.sh checks the control plane at 127.0.0.1:8080. The
		// installation directory at its host path: compose resolves the stack's paths there.
		NetworkMode: "host",
		Binds: []string{
			"/var/run/docker.sock:/var/run/docker.sock",
			dir + ":" + dir,
			"/var/lib/servera:/var/lib/servera",
		},
	}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Name: upgraderName, Config: cfg, HostConfig: host})
	if err != nil {
		return err
	}
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		_, _ = r.docker.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true})
		return err
	}
	r.log.Info("upgrader started", "version", req.Version, "agentOnly", req.AgentOnly)
	return nil
}

// UpgradeStatus reads the upgrader's status file and the end of its log.
func (r *Runtime) UpgradeStatus(ctx context.Context) (*protocol.UpgradeStatus, error) {
	st := &protocol.UpgradeStatus{}
	if b, err := os.ReadFile(upgradeStateDir + "/status.json"); err == nil {
		if err := json.Unmarshal(b, st); err != nil {
			return nil, fmt.Errorf("the upgrade status is not readable: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if b, err := os.ReadFile(upgradeStateDir + "/upgrade.log"); err == nil {
		if len(b) > upgradeLogTailKB<<10 {
			b = b[len(b)-upgradeLogTailKB<<10:]
		}
		st.Log = stripANSI(string(b))
	}
	if insp, err := r.docker.ContainerInspect(ctx, upgraderName, client.ContainerInspectOptions{}); err == nil && insp.Container.State != nil {
		st.Running = insp.Container.State.Running
	}
	return st, nil
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] == ';' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			if j < len(s) {
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
