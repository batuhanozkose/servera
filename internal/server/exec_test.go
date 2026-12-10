package server

import (
	"testing"

	"github.com/google/uuid"
)

func TestDeploymentNodeOf(t *testing.T) {
	n0 := uuid.New()
	n1 := uuid.New()
	dep := Deployment{NodeID: &n0, ReplicaNodes: []uuid.UUID{n0, n1}}

	if got := dep.NodeOf(0); got != n0 {
		t.Fatalf("replica 0: got %s, want %s", got, n0)
	}
	if got := dep.NodeOf(1); got != n1 {
		t.Fatalf("replica 1: got %s, want %s", got, n1)
	}
	// Negative or out-of-range replica indices must not panic and fall back to primary NodeID.
	if got := dep.NodeOf(-1); got != n0 {
		t.Fatalf("replica -1: got %s, want %s", got, n0)
	}
	if got := dep.NodeOf(5); got != n0 {
		t.Fatalf("replica 5: got %s, want %s", got, n0)
	}
}
