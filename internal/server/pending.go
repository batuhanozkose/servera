package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// variablesFingerprint hashes what a service's variables are made of: its own variables and
// the environment's shared ones, by key and raw value. Two equal fingerprints mean a deploy
// would see the same variables, so editing a value and putting it back counts as no change.
func variablesFingerprint(vars []Variable, serviceID uuid.UUID) string {
	lines := make([]string, 0, len(vars))
	for _, v := range vars {
		switch {
		case v.ServiceID == nil:
			lines = append(lines, "shared\x00"+v.Key+"\x00"+v.Value)
		case *v.ServiceID == serviceID:
			lines = append(lines, "own\x00"+v.Key+"\x00"+v.Value)
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\x01")))
	return hex.EncodeToString(sum[:])
}

// variablesChangedSince says whether a service's variables differ from those its deployment
// was built with. Deployments made before fingerprints were kept fall back to timestamps,
// which miss deletions but catch edits.
func variablesChangedSince(vars []Variable, serviceID uuid.UUID, depHash string, depCreated time.Time) bool {
	if depHash != "" {
		return variablesFingerprint(vars, serviceID) != depHash
	}
	for _, v := range vars {
		if (v.ServiceID == nil || *v.ServiceID == serviceID) && v.UpdatedAt.After(depCreated) {
			return true
		}
	}
	return false
}

// recordVariablesFingerprint keeps the fingerprint of the variables a deployment is built with.
func (s *Server) recordVariablesFingerprint(ctx context.Context, dep Deployment) error {
	vars, err := s.store.ListVariables(ctx, dep.EnvironmentID, nil, true)
	if err != nil {
		return err
	}
	return s.store.SetDeploymentVarsHash(ctx, dep.ID, variablesFingerprint(vars, dep.ServiceID))
}
