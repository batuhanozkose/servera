package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The API wraps a deployment with its replicas; waiting must read the status inside and stop
// once the deployment is active (it once read the wrapper and waited forever).
func TestWaitDeploymentReadsTheWrappedStatus(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/deployments/d1":
			status := "deploying"
			if polls.Add(1) > 1 {
				status = "active"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"deployment": map[string]any{"id": "d1", "status": status}, "replicas": []any{}})
		case "/api/v1/deployments/d1/logs":
			_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cl := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := waitDeployment(ctx, cl, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if d := out.(map[string]any)["deployment"].(Deployment); d.Status != "active" {
		t.Fatalf("status = %q, want active", d.Status)
	}
}

// A deployment that never finishes still gets an answer once the limit passes.
func TestWaitDeploymentStopsAtTheLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"deployment": map[string]any{"id": "d1", "status": "building"}})
	}))
	defer srv.Close()
	old := waitLimit
	waitLimit = time.Millisecond
	defer func() { waitLimit = old }()

	out, err := waitDeployment(context.Background(), &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out.(map[string]any)["note"]; !ok {
		t.Fatalf("want a note about the limit, got %v", out)
	}
}
