package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// networkName is the private network of an environment on a node.
func networkName(envID uuid.UUID) string { return "servera-env-" + compactID(envID) }

// compactID is the full id without dashes. Never shorten ids into names: the first
// characters of a UUIDv7 are a timestamp, so prefixes collide between objects created
// close together.
func compactID(id uuid.UUID) string { return strings.ReplaceAll(id.String(), "-", "") }

// workloadName is the container name of one replica of a deployment.
func workloadName(slug string, deploymentID uuid.UUID, replica int) string {
	if len(slug) > 24 {
		slug = slug[:24]
	}
	return fmt.Sprintf("srv-%s-%s-%d", strings.Trim(slug, "-"), compactID(deploymentID), replica)
}

// desiredState computes everything that must run on a node, from the database.
func (s *Server) desiredState(ctx context.Context, nodeID uuid.UUID) (protocol.DesiredState, error) {
	ds := protocol.DesiredState{Revision: time.Now().UnixNano()}
	deps, err := s.store.RunningDeployments(ctx)
	if err != nil {
		return ds, err
	}
	networks := map[string]bool{}
	volumes := map[string]bool{}
	// upstreams of active deployments per service instance, for routes
	upstreams := map[string][]string{}
	services := map[uuid.UUID]Service{}

	for _, d := range deps {
		if d.NodeID == nil || *d.NodeID != nodeID || d.Image == "" {
			continue
		}
		cfg := d.Config.Defaults()
		if cfg.Deploy.CronSchedule != "" {
			continue // cron services run as one-off containers, not long-running workloads
		}
		sv, ok := services[d.ServiceID]
		if !ok {
			sv, err = s.store.GetService(ctx, d.ServiceID)
			if err != nil {
				continue // service deleted
			}
			services[d.ServiceID] = sv
		}
		env, err := s.store.DeploymentEnv(ctx, d.ID)
		if err != nil {
			return ds, err
		}
		port := servicePort(cfg.Networking.Port, env)
		if _, ok := env["PORT"]; !ok && sv.Kind == "app" {
			env["PORT"] = strconv.Itoa(port)
		}
		vols, err := s.store.ServiceVolumes(ctx, d.ServiceID, d.EnvironmentID)
		if err != nil {
			return ds, err
		}
		var mounts []protocol.Mount
		for _, v := range vols {
			mounts = append(mounts, protocol.Mount{Volume: v.DockerName(), Path: v.MountPath})
			volumes[v.DockerName()] = true
		}
		net := networkName(d.EnvironmentID)
		networks[net] = true

		replicas := cfg.Deploy.Replicas
		if len(mounts) > 0 {
			replicas = 1 // a volume can be mounted by one container at a time
		}
		for i := 0; i < replicas; i++ {
			w := protocol.Workload{
				Name:          workloadName(sv.Slug, d.ID, i),
				DeploymentID:  d.ID.String(),
				ServiceID:     d.ServiceID.String(),
				EnvironmentID: d.EnvironmentID.String(),
				Replica:       i,
				Image:         d.Image,
				Env:           env,
				Network:       net,
				Aliases:       []string{sv.Slug, sv.Slug + ".servera.internal", sv.Slug + ".railway.internal"},
				Mounts:        mounts,
				Port:          port,
				Restart:       cfg.Deploy.RestartPolicy,
				MaxRestarts:   cfg.Deploy.MaxRestarts,
				CPUs:          cfg.Deploy.Resources.CPUs,
				MemoryMB:      cfg.Deploy.Resources.MemoryMB,
				StopTimeout:   max(cfg.Deploy.DrainSeconds, 10),
			}
			if cfg.Deploy.StartCommand != "" {
				w.Command = []string{cfg.Deploy.StartCommand}
			}
			if cfg.Deploy.HealthcheckPath != "" || sv.Kind == "app" {
				w.Healthcheck = &protocol.Healthcheck{Path: cfg.Deploy.HealthcheckPath, Timeout: cfg.Deploy.HealthcheckTimeout}
			}
			w.ConfigHash = hashWorkload(w)
			ds.Workloads = append(ds.Workloads, w)
			if d.Status == "active" || d.Status == "crashed" {
				key := d.ServiceID.String() + "/" + d.EnvironmentID.String()
				upstreams[key] = append(upstreams[key], w.Name+":"+strconv.Itoa(port))
			}
		}
	}

	// Routes for every domain whose service has an active deployment on this node.
	seenEnv := map[uuid.UUID]bool{}
	for _, d := range deps {
		if d.NodeID == nil || *d.NodeID != nodeID || seenEnv[d.EnvironmentID] {
			continue
		}
		seenEnv[d.EnvironmentID] = true
		domains, err := s.store.EnvironmentDomains(ctx, d.EnvironmentID)
		if err != nil {
			return ds, err
		}
		for _, dom := range domains {
			ups := upstreams[dom.ServiceID.String()+"/"+dom.EnvironmentID.String()]
			if dom.TargetPort != nil {
				for i, u := range ups {
					ups[i] = u[:strings.LastIndexByte(u, ':')+1] + strconv.Itoa(*dom.TargetPort)
				}
			}
			if len(ups) == 0 {
				continue
			}
			ds.Routes = append(ds.Routes, protocol.Route{Host: dom.Hostname, Upstreams: ups, TLS: s.tlsMode(dom.Hostname)})
		}
	}
	if s.cfg.PanelDomain != "" && s.cfg.PanelUpstream != "" {
		ds.Routes = append(ds.Routes, protocol.Route{Host: s.cfg.PanelDomain, Upstreams: []string{s.cfg.PanelUpstream}, TLS: s.tlsMode(s.cfg.PanelDomain)})
	}

	for n := range networks {
		ds.Networks = append(ds.Networks, protocol.Network{Name: n})
	}
	for v := range volumes {
		ds.Volumes = append(ds.Volumes, protocol.Volume{Name: v})
	}
	sort.Slice(ds.Networks, func(i, j int) bool { return ds.Networks[i].Name < ds.Networks[j].Name })
	sort.Slice(ds.Volumes, func(i, j int) bool { return ds.Volumes[i].Name < ds.Volumes[j].Name })
	sort.Slice(ds.Workloads, func(i, j int) bool { return ds.Workloads[i].Name < ds.Workloads[j].Name })
	sort.Slice(ds.Routes, func(i, j int) bool { return ds.Routes[i].Host < ds.Routes[j].Host })
	return ds, nil
}

// tlsMode decides how a hostname gets its certificate. *.localhost is plain HTTP for
// local development; everything else uses ACME (Let's Encrypt) unless TLS is disabled.
func (s *Server) tlsMode(host string) string {
	if s.cfg.DisableTLS || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "none"
	}
	return "acme"
}

func hashWorkload(w protocol.Workload) string {
	w.ConfigHash = ""
	raw, _ := json.Marshal(w) // map keys are sorted by encoding/json, so this is stable
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum[:12])
}

var _ = model.SourceRepo
