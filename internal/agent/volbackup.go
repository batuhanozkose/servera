package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Volume backups (ADR 0035): a helper container from the agent's own image mounts the volume and
// runs the archiver (or the extractor); the archive streams through the agent like a database dump.

// volumeHelper starts a container that mounts volume at /data and waits, for commands run in it.
func (r *Runtime) volumeHelper(ctx context.Context, image, volume string, readOnly bool) (string, func(), error) {
	if err := r.ensureImage(ctx, image); err != nil {
		return "", nil, err
	}
	name := "srv-volbak-" + strings.TrimPrefix(volume, "servera-vol-")
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:  name,
		Image: image,
		Config: &container.Config{
			Entrypoint: []string{"sh", "-c", "trap 'exit 0' TERM; while :; do sleep 1; done"},
			Labels:     map[string]string{LabelManaged: "true", LabelKind: "exec"},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: "none",
			Mounts:      []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: "/data", ReadOnly: readOnly}},
		},
	})
	if err != nil {
		return "", nil, err
	}
	done := func() {
		_, _ = r.docker.ContainerRemove(context.Background(), created.ID, client.ContainerRemoveOptions{Force: true})
	}
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		done()
		return "", nil, err
	}
	return created.ID, done, nil
}

// volumeUsers are the running workload containers that mount a volume.
func (r *Runtime) volumeUsers(ctx context.Context, volume string) ([]string, error) {
	list, err := r.docker.ContainerList(ctx, client.ContainerListOptions{
		Filters: client.Filters{}.Add("volume", volume).Add("label", LabelManaged+"=true").Add("label", LabelKind+"=workload"),
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(list.Items))
	for _, c := range list.Items {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// VolumeBackup archives a volume, pausing the containers that use it when asked.
func (r *Runtime) VolumeBackup(ctx context.Context, backupDir, image string, req protocol.VolumeBackupRequest) (*protocol.VolumeBackupResult, error) {
	helper, done, err := r.volumeHelper(ctx, image, req.Volume, true)
	if err != nil {
		return nil, err
	}
	defer done()
	if req.Pause {
		users, err := r.volumeUsers(ctx, req.Volume)
		if err != nil {
			return nil, err
		}
		for _, id := range users {
			if _, err := r.docker.ContainerPause(ctx, id, client.ContainerPauseOptions{}); err != nil {
				return nil, fmt.Errorf("pause the app for the copy: %w", err)
			}
			// Unpaused whatever happens to the copy, even if the request is cancelled.
			defer func(id string) {
				uctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_, _ = r.docker.ContainerUnpause(uctx, id, client.ContainerUnpauseOptions{})
			}(id)
		}
	}
	var stderr strings.Builder
	res, err := writeBackupFile(backupDir, req.Target, func(w io.Writer) error {
		code, err := r.execIn(ctx, helper, []string{"servera-agent", "volume-archive", "--dir", "/data"}, nil, w, &stderr)
		if err == nil && code != 0 {
			err = fmt.Errorf("the archiver exited with code %d: %s", code, strings.TrimSpace(stderr.String()))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	sum, err := parseArchiveSummary(stderr.String())
	if err != nil {
		return nil, err
	}
	out := &protocol.VolumeBackupResult{BackupResult: *res, Files: sum.Files, Changed: sum.Changed, Skipped: sum.Skipped}
	if req.Offsite != nil && req.OffsiteKey != "" {
		if err := uploadBackupFile(ctx, backupDir, req.Target, req.OffsiteKey, *req.Offsite); err != nil {
			out.OffsiteError = err.Error()
		}
	}
	return out, nil
}

// VolumeRestore verifies a backup, stops the containers using the volume, replaces its contents
// and starts them again.
func (r *Runtime) VolumeRestore(ctx context.Context, backupDir, image string, req protocol.VolumeRestoreRequest) error {
	file, cleanup, err := localOrOffsite(ctx, backupDir, req.Location, req.SHA256, req.Offsite)
	if err != nil {
		return err
	}
	defer cleanup()
	users, err := r.volumeUsers(ctx, req.Volume)
	if err != nil {
		return err
	}
	for _, id := range users {
		r.restoring.Store(id, true)
	}
	defer func() {
		for _, id := range users {
			r.restoring.Delete(id)
		}
	}()
	timeout := 30
	for _, id := range users {
		if _, err := r.docker.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &timeout}); err != nil {
			return fmt.Errorf("stop the app for the restore: %w", err)
		}
	}
	// Started again however the restore ends: a failed restore leaves the app on what was there.
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, id := range users {
			_, _ = r.docker.ContainerStart(sctx, id, client.ContainerStartOptions{})
		}
	}()
	helper, done, err := r.volumeHelper(ctx, image, req.Volume, false)
	if err != nil {
		return err
	}
	defer done()
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var stderr strings.Builder
	code, err := r.execIn(ctx, helper, []string{"servera-agent", "volume-extract", "--dir", "/data"}, f, io.Discard, &stderr)
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New("restore: " + strings.TrimSpace(stderr.String()))
	}
	return nil
}
