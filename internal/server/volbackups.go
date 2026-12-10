package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Backups of app volumes (ADR 0035): a tar of the volume, stored, copied off-site, kept and
// restored like a database's dumps, in the same table (kind 'volume').

const (
	// volumeBackupSchedule is a new app volume's: daily, the dashboard's "Every day".
	volumeBackupSchedule  = "17 3 * * *"
	volumeBackupRetention = 7
)

// withVolumeBackups turns daily backups on for an app service that gets a volume, unless it
// already has a schedule. Databases keep their own backups.
func withVolumeBackups(cfg model.ServiceConfig, kind string) model.ServiceConfig {
	if kind == "database" || cfg.Backup.Schedule != "" {
		return cfg
	}
	cfg.Backup.Schedule = volumeBackupSchedule
	if cfg.Backup.RetentionDays == 0 {
		cfg.Backup.RetentionDays = volumeBackupRetention
	}
	return cfg
}

// enableVolumeBackups is withVolumeBackups for a service that exists, in one environment.
func (s *Server) enableVolumeBackups(ctx context.Context, sv Service, envID uuid.UUID) {
	inst, err := s.store.GetInstance(ctx, sv.ID, envID)
	if err != nil {
		return
	}
	if cfg := withVolumeBackups(inst.Config, sv.Kind); cfg.Backup != inst.Config.Backup {
		_ = s.store.UpdateInstanceConfig(ctx, sv.ID, envID, cfg)
	}
}

// serviceVolume is the service's volume in an environment, once it exists on a server.
func (s *Server) serviceVolume(ctx context.Context, serviceID, envID uuid.UUID) (Volume, error) {
	vols, err := s.store.ServiceVolumes(ctx, serviceID, envID)
	if err != nil || len(vols) == 0 {
		return Volume{}, errors.New("this service has no volume")
	}
	v := vols[0]
	if v.NodeID == nil {
		return v, errors.New("the volume does not exist on a server yet: deploy the service first")
	}
	return v, nil
}

// runVolumeBackup archives the service's volume on the server that keeps it.
func (s *Server) runVolumeBackup(ctx context.Context, sv Service, envID uuid.UUID, trigger string) (Backup, error) {
	v, err := s.serviceVolume(ctx, sv.ID, envID)
	if err != nil {
		return Backup{}, err
	}
	if !s.hub.Online(*v.NodeID) {
		return Backup{}, errors.New("the server that keeps the volume is offline")
	}
	inst, err := s.store.GetInstance(ctx, sv.ID, envID)
	if err != nil {
		return Backup{}, err
	}
	b, err := s.store.CreateBackup(ctx, sv.ID, envID, "volume", trigger)
	if err != nil {
		return b, err
	}
	_ = s.store.SetBackupRunning(ctx, b.ID, *v.NodeID)
	b.Location = fmt.Sprintf("%s/%s/%s-%s.tar.gz", envID, sv.ID, time.Now().UTC().Format("20060102T150405Z"), b.ID)
	req := protocol.VolumeBackupRequest{BackupID: b.ID.String(), Volume: v.DockerName(), Target: b.Location, Pause: inst.Config.Backup.Pause}
	if t, err := s.backupTarget(ctx); err == nil && t != nil {
		req.Offsite, req.OffsiteKey = t, offsiteKey(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	var res protocol.VolumeBackupResult
	if err := s.hub.RequestOK(ctx, *v.NodeID, protocol.RequestVolumeBackup, req, nil, &res); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unknown request kind") {
			msg = "this server's agent is older than volume backups: upgrade Servera on it (Settings → Updates → Upgrade Servers)"
		}
		_ = s.store.FinishBackup(context.Background(), b.ID, "failed", msg, "", "", 0)
		b.Status, b.StatusDetail = "failed", msg
		s.emitBackupFailed(b, msg)
		return b, errors.New(msg)
	}
	_ = s.store.FinishBackup(context.Background(), b.ID, "succeeded", changedNote(res.Changed), res.Location, res.SHA256, res.SizeBytes)
	if req.Offsite != nil {
		status, detail := "uploaded", ""
		if res.OffsiteError != "" {
			status, detail = "failed", res.OffsiteError
			s.emitBackupFailed(b, "the backup succeeded but its off-site copy failed (will retry): "+res.OffsiteError)
		}
		_ = s.store.SetBackupOffsite(context.Background(), b.ID, req.OffsiteKey, status, detail)
	}
	return s.store.GetBackup(context.Background(), b.ID)
}

// changedNote says which files changed while a running app's volume was copied: their copies may
// not be whole (a database file mid-write), which pausing the app for the copy avoids.
func changedNote(changed []string) string {
	if len(changed) == 0 {
		return ""
	}
	shown := firstN(changed, 3)
	more := ""
	if len(changed) > len(shown) {
		more = fmt.Sprintf(" and %d more", len(changed)-len(shown))
	}
	return fmt.Sprintf("%s changed while copied: %s%s. Pause the app during backups to copy them whole.",
		plural(len(changed), "file"), strings.Join(shown, ", "), more)
}

// restoreVolumeBackup backs up what the volume holds now, then replaces it with the backup; the app
// stops for the restore and starts again after it.
func (s *Server) restoreVolumeBackup(ctx context.Context, b Backup) error {
	sv, err := s.store.GetService(ctx, b.ServiceID)
	if err != nil {
		return err
	}
	v, err := s.serviceVolume(ctx, b.ServiceID, b.EnvironmentID)
	if err != nil {
		return err
	}
	if _, err := s.runVolumeBackup(ctx, sv, b.EnvironmentID, "pre-restore"); err != nil {
		return fmt.Errorf("the backup of the current contents failed, so nothing was restored: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	return s.hub.RequestOK(ctx, *v.NodeID, protocol.RequestVolumeRestore, protocol.VolumeRestoreRequest{
		BackupID: b.ID.String(), Volume: v.DockerName(), Location: b.Location, SHA256: b.SHA256, Offsite: s.offsiteRef(ctx, b),
	}, nil, nil)
}
