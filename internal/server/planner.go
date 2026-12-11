package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

const meshListenPort = 51820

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

// addressName is the container that holds a service's address on a node (ADR 0028).
func addressName(slug string, envID uuid.UUID) string {
	if len(slug) > 20 {
		slug = slug[:20]
	}
	return fmt.Sprintf("srv-addr-%s-%s", strings.Trim(slug, "-"), compactID(envID))
}

// planProxies gives a node whose agent predates address holders the services of its environments
// that run on other nodes, through proxies holding their names.
func (s *Server) planProxies(ctx context.Context, ds *protocol.DesiredState, nodeID uuid.UUID, plan []planDeployment,
	localEnvs map[uuid.UUID]bool, localServices map[string]bool, replicaIPs func(uuid.UUID) []string) error {
	for _, d := range plan {
		if *d.NodeID == nodeID || !localEnvs[d.EnvironmentID] || localServices[d.ServiceID.String()+"/"+d.EnvironmentID.String()] {
			continue
		}
		if d.Status != "active" && d.Status != "crashed" {
			continue
		}
		ips := replicaIPs(d.ID)
		if len(ips) == 0 {
			if s.hub.awaitingReport(*d.NodeID) {
				return errAddressesPending
			}
			continue
		}
		slug := d.service.Slug
		if len(slug) > 20 {
			slug = slug[:20]
		}
		ds.Proxies = append(ds.Proxies, protocol.Proxy{
			Name:    fmt.Sprintf("srv-proxy-%s-%s", strings.Trim(slug, "-"), compactID(d.EnvironmentID)),
			Network: networkName(d.EnvironmentID),
			Aliases: serviceAliases(d.service.Slug, d.Config.Networking.Aliases),
			Port:    d.port,
			Target:  ips[0] + ":" + strconv.Itoa(d.port),
		})
	}
	return nil
}

// serviceAliases are the private hostnames of a service: its slug and any extra aliases (such as
// its Railway private name), each bare and under .servera.internal and .railway.internal.
func serviceAliases(slug string, extra []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range append([]string{slug}, extra...) {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name, name+".servera.internal", name+".railway.internal")
	}
	return out
}

// planDeployment is a running deployment with everything the planner needs.
type planDeployment struct {
	Deployment
	service Service
	env     map[string]string
	port    int
}

// clusterSnapshot holds the read-only cluster-wide state loaded once per PushAll and shared
// across every node's desiredState computation. Node-specific lookups and side effects
// (GetNode, EnsureNodeNetwork, hasFeature, awaitingReport) stay per-node.
type clusterSnapshot struct {
	plan         []planDeployment
	crons        []Deployment
	domainsByEnv map[uuid.UUID][]Domain
	withDomain   map[string]bool
	volumesBySvc map[[2]uuid.UUID][]Volume
	haPrimaries  map[[2]uuid.UUID]bool
	takeovers    *takeoverPlan
}

func (s *Server) loadClusterSnapshot(ctx context.Context) (*clusterSnapshot, error) {
	deps, err := s.store.RunningDeployments(ctx)
	if err != nil {
		return nil, err
	}
	svcIDSet := map[uuid.UUID]struct{}{}
	envIDSet := map[uuid.UUID]struct{}{}
	var crons []Deployment
	var nonCron []Deployment
	for _, d := range deps {
		if d.NodeID == nil || d.Image == "" {
			continue
		}
		envIDSet[d.EnvironmentID] = struct{}{}
		if d.Config.Defaults().Deploy.CronSchedule != "" {
			crons = append(crons, d)
			continue
		}
		svcIDSet[d.ServiceID] = struct{}{}
		nonCron = append(nonCron, d)
	}
	svcIDs := make([]uuid.UUID, 0, len(svcIDSet))
	for id := range svcIDSet {
		svcIDs = append(svcIDs, id)
	}
	envIDs := make([]uuid.UUID, 0, len(envIDSet))
	for id := range envIDSet {
		envIDs = append(envIDs, id)
	}
	services, err := s.store.ServicesByID(ctx, svcIDs)
	if err != nil {
		return nil, err
	}
	plan := make([]planDeployment, 0, len(nonCron))
	for _, d := range nonCron {
		sv, ok := services[d.ServiceID]
		if !ok {
			continue // deleted
		}
		env, err := s.store.DeploymentEnv(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		cfg := d.Config.Defaults()
		pd := planDeployment{Deployment: d, service: sv, env: env, port: servicePort(cfg.Networking.Port, env)}
		if _, ok := env["PORT"]; !ok && sv.Kind == "app" {
			env["PORT"] = strconv.Itoa(pd.port)
		}
		plan = append(plan, pd)
	}
	domainsByEnv, err := s.store.EnvironmentsDomains(ctx, envIDs)
	if err != nil {
		return nil, err
	}
	withDomain := map[string]bool{}
	for _, doms := range domainsByEnv {
		for _, dom := range doms {
			withDomain[dom.ServiceID.String()+"/"+dom.EnvironmentID.String()] = true
		}
	}
	volumesBySvc, err := s.store.EnvironmentsVolumes(ctx, envIDs)
	if err != nil {
		return nil, err
	}
	haPrimaries, err := s.store.StandbyPrimaries(ctx)
	if err != nil {
		return nil, err
	}
	takeovers, err := s.loadTakeoverPlan(ctx)
	if err != nil {
		return nil, err
	}
	if takeovers != nil {
		for k := range takeovers.byDB {
			haPrimaries[k] = true
		}
	}
	return &clusterSnapshot{
		plan:         plan,
		crons:        crons,
		domainsByEnv: domainsByEnv,
		withDomain:   withDomain,
		volumesBySvc: volumesBySvc,
		haPrimaries:  haPrimaries,
		takeovers:    takeovers,
	}, nil
}

// desiredState computes everything that must run on a node, from the database and the
// workload addresses nodes report:
//   - workloads, networks and volumes of the deployments placed on this node
//   - the WireGuard mesh (peers, routes, firewall rules)
//   - proxies for services of local environments that run on other nodes
//   - edge routes for every domain: local workloads by name, remote ones by mesh address
func (s *Server) desiredState(ctx context.Context, nodeID uuid.UUID) (protocol.DesiredState, error) {
	snap, err := s.loadClusterSnapshot(ctx)
	if err != nil {
		return protocol.DesiredState{Revision: time.Now().UnixNano()}, err
	}
	return s.desiredStateWithSnapshot(ctx, nodeID, snap)
}

func (s *Server) desiredStateWithSnapshot(ctx context.Context, nodeID uuid.UUID, snap *clusterSnapshot) (protocol.DesiredState, error) {
	ds := protocol.DesiredState{Revision: time.Now().UnixNano()}
	self, err := s.store.GetNode(ctx, nodeID)
	if err != nil {
		return ds, err
	}

	plan := snap.plan
	domainsByEnv := snap.domainsByEnv
	withDomain := snap.withDomain
	haPrimaries := snap.haPrimaries
	takeovers := snap.takeovers

	networks := map[string]protocol.Network{}
	volumes := map[string]bool{}
	for _, d := range snap.crons {
		if *d.NodeID != nodeID {
			continue
		}
		for _, v := range snap.volumesBySvc[[2]uuid.UUID{d.ServiceID, d.EnvironmentID}] {
			volumes[v.DockerName()] = true
		}
	}
	localEnvs := map[uuid.UUID]bool{}
	envNet := func(envID uuid.UUID) (protocol.Network, error) {
		name := networkName(envID)
		if n, ok := networks[name]; ok {
			return n, nil
		}
		n := protocol.Network{Name: name}
		if self.MeshIndex != nil {
			sn, err := s.store.EnsureNodeNetwork(ctx, nodeID, *self.MeshIndex, envID, s.envNetworksOn(nodeID))
			if err != nil {
				return n, err
			}
			n.Subnet = sn
		}
		networks[name] = n
		return n, nil
	}

	// A node whose agent predates address holders keeps the names on its containers and reaches
	// other nodes' services through proxies, as before (ADR 0028).
	holders := s.hub.hasFeature(nodeID, protocol.FeatureAddresses)

	var guarded map[[2]uuid.UUID]string // database → its primary container on this node
	if takeovers != nil {
		guarded = map[[2]uuid.UUID]string{}
	}

	// Workloads on this node.
	localServices := map[string]bool{} // serviceID/envID with a local deployment
	for _, d := range plan {
		if *d.NodeID != nodeID && len(d.ReplicaNodes) == 0 {
			continue
		}
		cfg := d.Config.Defaults()
		vols := snap.volumesBySvc[[2]uuid.UUID{d.ServiceID, d.EnvironmentID}]
		replicas := cfg.Deploy.Replicas
		if len(vols) > 0 {
			replicas = 1 // a volume can be mounted by one container at a time
		}
		// The replicas this node runs: all of them, unless they are spread across nodes (ADR 0031).
		var mine []int
		for i := 0; i < replicas; i++ {
			if d.NodeOf(i) == nodeID {
				mine = append(mine, i)
			}
		}
		if len(mine) == 0 {
			continue
		}
		var mounts []protocol.Mount
		for _, v := range vols {
			mounts = append(mounts, protocol.Mount{Volume: v.DockerName(), Path: v.MountPath})
			volumes[v.DockerName()] = true
		}
		net, err := envNet(d.EnvironmentID)
		if err != nil {
			return ds, err
		}
		localEnvs[d.EnvironmentID] = true
		localServices[d.ServiceID.String()+"/"+d.EnvironmentID.String()] = true

		for _, i := range mine {
			w := protocol.Workload{
				Name:          workloadName(d.service.Slug, d.ID, i),
				DeploymentID:  d.ID.String(),
				ServiceID:     d.ServiceID.String(),
				EnvironmentID: d.EnvironmentID.String(),
				Replica:       i,
				Image:         d.Image,
				Env:           d.env,
				Network:       net.Name,
				Aliases:       serviceAliases(d.service.Slug, cfg.Networking.Aliases),
				Mounts:        mounts,
				Port:          d.port,
				Restart:       cfg.Deploy.RestartPolicy,
				MaxRestarts:   cfg.Deploy.MaxRestarts,
				CPUs:          cfg.Deploy.Resources.CPUs,
				MemoryMB:      cfg.Deploy.Resources.MemoryMB,
				StopTimeout:   max(cfg.Deploy.DrainSeconds, 10),
			}
			if cfg.Deploy.StartCommand != "" {
				w.Command = []string{cfg.Deploy.StartCommand}
			}
			w.WaitForPort = d.service.Kind == "database" || withDomain[d.ServiceID.String()+"/"+d.EnvironmentID.String()]
			if cfg.Deploy.HealthcheckPath != "" || d.service.Kind == "app" {
				w.Healthcheck = &protocol.Healthcheck{Path: cfg.Deploy.HealthcheckPath, Timeout: cfg.Deploy.HealthcheckTimeout}
			}
			// The names belong to the service's address holder (ADR 0028), not its containers.
			// The hash still covers them, so containers made before holders existed are not
			// replaced for it: they keep their names until their next deploy, and meanwhile a
			// name resolves to both, which reach the same container.
			w.ConfigHash = hashWorkload(w)
			// The hash is of the service's own policy: supervision (ADR 0032) is applied in place by
			// the agent, so a database gaining or losing its standby keeps running.
			w.Restart = restartFor(w.Restart, d.service, d.EnvironmentID, haPrimaries)
			dbKey := [2]uuid.UUID{d.ServiceID, d.EnvironmentID}
			if r, ok := takeovers.register(dbKey); ok {
				// Its register's guard keeps its waiting for the standby (ADR 0033), and the agent does
				// not start it for an older epoch than it knows.
				w.TakeoverKey, w.TakeoverEpoch = r.Key(), r.Epoch
				guarded[dbKey] = w.Name
			} else if haPrimaries[dbKey] {
				w.SyncStandby = standbySlot
			}
			if holders {
				w.Aliases = nil
			}
			ds.Workloads = append(ds.Workloads, w)
		}
	}

	// Addresses of running replicas, reported by their nodes.
	// A node gone for longer than an agent restart takes no traffic (ADR 0031).
	// When none of a deployment's replicas is on a routable node, the others stay: a wrong guess
	// must never leave a service without a target, and there is nothing better to send traffic to.
	statusIPs := func(sts []protocol.WorkloadStatus) []string {
		var ips []string
		for _, ws := range sts {
			if ws.IP != "" && (ws.State == protocol.StateHealthy || ws.State == protocol.StateStarting) {
				ips = append(ips, ws.IP)
			}
		}
		sort.Strings(ips)
		return ips
	}
	replicaIPs := func(depID uuid.UUID) []string {
		if ips := statusIPs(s.hub.WorkloadStatusesBy(depID, s.hub.Routable)); len(ips) > 0 {
			return ips
		}
		return statusIPs(s.hub.WorkloadStatuses(depID))
	}

	// For replicas spread across nodes (ADR 0031): the addresses of a deployment's replicas on this
	// node, and on the others.
	ipsBy := func(depID uuid.UUID, local bool) []string {
		side := func(n uuid.UUID) bool { return (n == nodeID) == local }
		if local {
			return statusIPs(s.hub.WorkloadStatusesBy(depID, side)) // this node is the one asking
		}
		// Other nodes' replicas: those on silent nodes only when no replica anywhere else answers.
		if len(statusIPs(s.hub.WorkloadStatusesBy(depID, s.hub.Routable))) > 0 {
			return statusIPs(s.hub.WorkloadStatusesBy(depID, func(n uuid.UUID) bool { return side(n) && s.hub.Routable(n) }))
		}
		return statusIPs(s.hub.WorkloadStatusesBy(depID, side))
	}
	// replicasOf is how many replicas a deployment runs (one for a service with a volume).
	replicasOf := func(d planDeployment) int {
		n := max(d.Config.Defaults().Deploy.Replicas, 1)
		if len(snap.volumesBySvc[[2]uuid.UUID{d.ServiceID, d.EnvironmentID}]) > 0 {
			n = 1
		}
		return n
	}
	// remoteReport is whether a spread deployment waits for another node's first report.
	remotePending := func(d planDeployment) bool {
		for _, n := range d.Nodes() {
			if n != nodeID && s.hub.awaitingReport(n) {
				return true
			}
		}
		return false
	}

	// Addresses (ADR 0028): every service of a local environment has one on this node, whether it
	// runs here, on another node, or nowhere right now. It forwards to the replicas that serve:
	// the live deployment's, or a deploying one's when nothing is live (a service with a volume
	// stops its previous deployment before the next one starts).
	if !holders {
		if err := s.planProxies(ctx, &ds, nodeID, plan, localEnvs, localServices, replicaIPs); err != nil {
			return ds, err
		}
	}
	envIDs := make([]uuid.UUID, 0, len(localEnvs))
	for id := range localEnvs {
		envIDs = append(envIDs, id)
	}
	if !holders {
		envIDs = nil
	}
	addressed, err := s.store.AddressedServices(ctx, envIDs)
	if err != nil {
		return ds, err
	}
	serving := map[string][]planDeployment{}
	for _, d := range plan {
		key := d.ServiceID.String() + "/" + d.EnvironmentID.String()
		switch d.Status {
		case "active", "crashed", "deploying":
			serving[key] = append(serving[key], d)
		}
	}
	if holders {
		ds.Addresses = []protocol.Address{}
	}
	for _, a := range addressed {
		key := a.ID.String() + "/" + a.EnvironmentID.String()
		deps := serving[key]
		if slices.ContainsFunc(deps, func(d planDeployment) bool { return d.Status != "deploying" }) {
			deps = slices.DeleteFunc(slices.Clone(deps), func(d planDeployment) bool { return d.Status == "deploying" })
		}
		addr := protocol.Address{
			Name:      addressName(a.Slug, a.EnvironmentID),
			Network:   networkName(a.EnvironmentID),
			ServiceID: a.ID.String(),
			Aliases:   serviceAliases(a.Slug, a.Aliases),
			Local:     []string{},
			Remote:    []string{},
		}
		for _, d := range deps {
			if len(d.ReplicaNodes) > 0 {
				n := replicasOf(d)
				for i := 0; i < n; i++ {
					if d.NodeOf(i) == nodeID {
						addr.Local = append(addr.Local, workloadName(d.service.Slug, d.ID, i))
					}
				}
				remote := ipsBy(d.ID, false)
				if len(remote) == 0 && remotePending(d) {
					return ds, errAddressesPending
				}
				addr.Remote = append(addr.Remote, remote...)
				continue
			}
			if *d.NodeID == nodeID {
				n := d.Config.Defaults().Deploy.Replicas
				if len(snap.volumesBySvc[[2]uuid.UUID{d.ServiceID, d.EnvironmentID}]) > 0 {
					n = 1
				}
				for i := 0; i < max(n, 1); i++ {
					addr.Local = append(addr.Local, workloadName(d.service.Slug, d.ID, i))
				}
				continue
			}
			ips := replicaIPs(d.ID)
			if len(ips) == 0 && s.hub.awaitingReport(*d.NodeID) {
				return ds, errAddressesPending
			}
			addr.Remote = append(addr.Remote, ips...)
		}
		if _, err := envNet(a.EnvironmentID); err != nil {
			return ds, err
		}
		ds.Addresses = append(ds.Addresses, addr)
	}

	upstreams := map[string][]string{}
	publicTargets := map[string]bool{}
	for _, d := range plan {
		if d.Status != "active" && d.Status != "crashed" {
			continue
		}
		key := d.ServiceID.String() + "/" + d.EnvironmentID.String()
		if len(d.ReplicaNodes) > 0 {
			n := replicasOf(d)
			for i := 0; i < n; i++ {
				if d.NodeOf(i) == nodeID {
					upstreams[key] = append(upstreams[key], workloadName(d.service.Slug, d.ID, i)+":"+strconv.Itoa(d.port))
				}
			}
			if withDomain[key] {
				for _, ip := range ipsBy(d.ID, true) {
					publicTargets[ip+":"+strconv.Itoa(d.port)] = true
				}
			}
			remote := ipsBy(d.ID, false)
			if len(remote) == 0 && remotePending(d) {
				return ds, errAddressesPending
			}
			for _, ip := range remote {
				upstreams[key] = append(upstreams[key], ip+":"+strconv.Itoa(d.port))
			}
			continue
		}
		if *d.NodeID == nodeID {
			n := d.Config.Defaults().Deploy.Replicas
			if len(snap.volumesBySvc[[2]uuid.UUID{d.ServiceID, d.EnvironmentID}]) > 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				upstreams[key] = append(upstreams[key], workloadName(d.service.Slug, d.ID, i)+":"+strconv.Itoa(d.port))
			}
			if withDomain[key] {
				ips := replicaIPs(d.ID)
				if len(ips) == 0 && s.hub.awaitingReport(nodeID) {
					return ds, errAddressesPending
				}
				for _, ip := range ips {
					publicTargets[ip+":"+strconv.Itoa(d.port)] = true
				}
			}
		} else {
			ips := replicaIPs(d.ID)
			if len(ips) == 0 && s.hub.awaitingReport(*d.NodeID) {
				return ds, errAddressesPending
			}
			for _, ip := range ips {
				upstreams[key] = append(upstreams[key], ip+":"+strconv.Itoa(d.port))
			}
		}
	}
	for _, domains := range domainsByEnv {
		for _, dom := range domains {
			ups := append([]string(nil), upstreams[dom.ServiceID.String()+"/"+dom.EnvironmentID.String()]...)
			if dom.TargetPort != nil {
				for i, u := range ups {
					ups[i] = u[:strings.LastIndexByte(u, ':')+1] + strconv.Itoa(*dom.TargetPort)
				}
			}
			if len(ups) == 0 {
				continue
			}
			if dom.Hostname == s.cfg.PanelDomain || (s.storageEnabled() && dom.Hostname == s.storageHost()) {
				continue // Servera's own hosts never go to a service (the API refuses them too)
			}
			ds.Routes = append(ds.Routes, protocol.Route{Host: dom.Hostname, Upstreams: ups, TLS: s.tlsMode(dom.Hostname),
				ServiceID: dom.ServiceID.String(), EnvironmentID: dom.EnvironmentID.String()})
		}
	}
	if s.cfg.PanelDomain != "" && s.cfg.PanelUpstream != "" && s.isControlPlaneNode(ctx, nodeID) {
		ds.Routes = append(ds.Routes, protocol.Route{Host: s.cfg.PanelDomain, Upstreams: []string{s.cfg.PanelUpstream}, TLS: s.tlsMode(s.cfg.PanelDomain)})
		if s.storageEnabled() {
			ds.Routes = append(ds.Routes, protocol.Route{Host: s.storageHost(), Upstreams: []string{s.cfg.StorageGatewayUpstream}, TLS: s.tlsMode(s.storageHost())})
		}
	}

	// Mesh.
	if self.MeshIndex != nil {
		mesh := &protocol.Mesh{
			Index:      *self.MeshIndex,
			Address:    fmt.Sprintf("10.127.0.%d/16", *self.MeshIndex),
			ListenPort: meshListenPort,
		}
		nodes, err := s.store.ListNodes(ctx)
		if err != nil {
			return ds, err
		}
		for _, n := range nodes {
			if n.ID == nodeID || n.MeshIndex == nil || n.WGPublicKey == "" || n.Status == "disabled" {
				continue
			}
			mesh.Peers = append(mesh.Peers, protocol.MeshPeer{
				Index: *n.MeshIndex, PublicKey: n.WGPublicKey, Endpoint: n.MeshEndpoint,
				AllowedIPs: []string{fmt.Sprintf("10.127.0.%d/32", *n.MeshIndex), fmt.Sprintf("10.%d.0.0/16", 128+*n.MeshIndex)},
			})
		}
		for envID := range localEnvs {
			subnets, err := s.store.EnvironmentSubnets(ctx, envID)
			if err != nil {
				return ds, err
			}
			rule := protocol.MeshEnvRule{LocalSubnet: subnets[nodeID]}
			for id, sn := range subnets {
				if id != nodeID {
					rule.PeerSubnets = append(rule.PeerSubnets, sn)
				}
			}
			sort.Strings(rule.PeerSubnets)
			if rule.LocalSubnet != "" && len(rule.PeerSubnets) > 0 {
				mesh.EnvRules = append(mesh.EnvRules, rule)
			}
		}
		for t := range publicTargets {
			mesh.PublicTargets = append(mesh.PublicTargets, t)
		}
		sort.Slice(mesh.Peers, func(i, j int) bool { return mesh.Peers[i].Index < mesh.Peers[j].Index })
		sort.Slice(mesh.EnvRules, func(i, j int) bool { return mesh.EnvRules[i].LocalSubnet < mesh.EnvRules[j].LocalSubnet })
		sort.Strings(mesh.PublicTargets)
		ds.Mesh = mesh
	}

	for _, n := range networks {
		ds.Networks = append(ds.Networks, n)
	}
	for v := range volumes {
		ds.Volumes = append(ds.Volumes, protocol.Volume{Name: v})
	}
	sort.Slice(ds.Networks, func(i, j int) bool { return ds.Networks[i].Name < ds.Networks[j].Name })
	sort.Slice(ds.Volumes, func(i, j int) bool { return ds.Volumes[i].Name < ds.Volumes[j].Name })
	sort.Slice(ds.Workloads, func(i, j int) bool { return ds.Workloads[i].Name < ds.Workloads[j].Name })
	sort.Slice(ds.Routes, func(i, j int) bool { return ds.Routes[i].Host < ds.Routes[j].Host })
	tcp, err := s.planTCPProxies(ctx, plan, nodeID)
	if err != nil {
		return ds, err
	}
	ds.Proxies = append(ds.Proxies, tcp...)
	sort.Slice(ds.Proxies, func(i, j int) bool { return ds.Proxies[i].Name < ds.Proxies[j].Name })
	ds.Takeover = takeovers.forNode(nodeID, guarded)
	return ds, nil
}

// isControlPlaneNode: the dashboard route is served by the node that runs the control
// plane (the bootstrap node), whose edge can reach servera-server by name.
func (s *Server) isControlPlaneNode(ctx context.Context, nodeID uuid.UUID) bool {
	if s.cfg.BootstrapNodeName == "" {
		return true
	}
	n, err := s.store.NodeByName(ctx, s.cfg.BootstrapNodeName)
	return err == nil && n.ID == nodeID
}

// tlsMode decides how a hostname gets its certificate. *.localhost is plain HTTP for
// local development; everything else uses ACME (Let's Encrypt) unless TLS is disabled.
func (s *Server) tlsMode(host string) string {
	if s.cfg.DisableTLS || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "none"
	}
	switch s.cfg.TLSMode {
	case "internal", "none":
		return s.cfg.TLSMode // private networks: Caddy's own CA, or plain HTTP
	}
	return "acme"
}

// hashWorkload covers only what requires recreating the container. Health-check
// settings are applied by the agent and must not restart running containers.
func hashWorkload(w protocol.Workload) string {
	w.ConfigHash = ""
	w.SyncStandby = ""
	w.Healthcheck = nil
	w.WaitForPort = false

	raw, _ := json.Marshal(w) // map keys are sorted by encoding/json, so this is stable
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum[:12])
}

// restartFor is the restart policy of a workload: "supervised" for a database that has a standby
// and for a standby (ADR 0032), so Docker never starts either on its own after a power cut.
func restartFor(policy string, sv Service, envID uuid.UUID, haPrimaries map[[2]uuid.UUID]bool) string {
	if sv.StandbyOf != nil || haPrimaries[[2]uuid.UUID{sv.ID, envID}] {
		return "supervised"
	}
	return policy
}
