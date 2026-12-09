# 0011. Multi-node: WireGuard mesh, routed subnets, proxies for remote services

- **Status:** Accepted
- **Date:** 2026-12-07
- **Refines:** [0009 Private networking](0009-networking.md)

## Context

A Servera installation must grow from one server to many: new services land on the node with the
most free memory, a service in one environment can run on a different node than its database, a node
can be drained for maintenance, and services, including their volumes, can move between nodes. Traffic
between nodes must be encrypted, and projects must stay isolated from each other across nodes.

## Decision

**Joining.** An owner creates a node in the dashboard and gets a one-time join command with a node
token. The agent on the new server dials the control plane over its public HTTPS URL (WebSocket) and
reports its WireGuard public key and mesh endpoint.

**Mesh.** Every node gets an index *N* (1-126) and runs a WireGuard interface `servera0` with address
`10.127.0.N/16` (UDP 51820). Peers are the other nodes; their public keys and endpoints come from the
control plane in the desired state. A small privileged helper container (`servera-mesh`, host network,
same image as the agent) applies interface, routes and firewall rules; the agent itself stays
unprivileged on its bridge network.

**Addressing.** Each environment network on node *N* gets a /24 from `10.(128+N).0.0/16`, allocated by
the control plane and stored (`node_networks`), so container addresses are routable across the mesh
without NAT. Routes to every peer's `/16` point at `servera0`.

*Amended:* a node has 256 such subnets, and preview environments come and go, so they are handed
out again. The agent removes the network of an environment gone from its node once it is ten
minutes old (`SERVERA_NETWORK_GRACE`; a one-off may have created it before the desired state
lists it) and nothing but the edge and the agent is attached, ten per pass, and reports the
environment networks it still has. The control plane frees a deleted environment's subnet ten minutes after
the deletion (`SERVERA_SUBNET_REUSE_AFTER`) and only once the node's report no longer lists its
network: a network Docker cannot remove keeps its subnet, which a new network would collide with.
A node whose agent does not report its networks reuses nothing.

**Isolation.** Firewall rules (chain `SERVERA-MESH`, hooked into `DOCKER-USER`) accept mesh traffic
into an environment network only from the *same environment's* subnets on other nodes, accept traffic
from peer node addresses only to ports of workloads that have public routes (edge-to-edge forwarding),
and drop everything else arriving on `servera0`. Container subnets are unreachable from any non-mesh,
non-bridge interface. Environment traffic keeps its source address over the mesh (no masquerade) so
these rules can see which environment it comes from.

**Service names across nodes.** Docker's DNS only knows local containers. For every service of an
environment that runs on another node, the agent starts a tiny TCP proxy container (the agent binary in
proxy mode) on the local environment network carrying the service's names (`<service>`,
`<service>.servera.internal`, `<service>.railway.internal`), forwarding to the remote container's mesh
address. Applications see the same hostnames wherever services run. TCP only.

**Edge.** Every node's edge proxy serves every domain: local workloads by container name, remote ones by
mesh address. DNS can point at any node (or several).

**Placement.** Services with a volume stay on the volume's node. Others go to their previous node, else
the schedulable node with the most free memory. Nodes can be cordoned (no new placements) and drained
(stateless services are redeployed elsewhere; stateful ones are listed for an explicit move).

**Moving a volume.** The service is stopped, then the target node starts a receiver container and the
source node a sender container, both on the host network, streaming a tar of the volume directly over
the mesh with a one-time token and a SHA-256 checksum verified before the move is committed. The source
volume is kept (renamed in the dashboard as "left on <node>") until the owner deletes it, so a move can
be undone.

## Alternatives considered

- **Docker Swarm overlay:** requires Swarm; overlay encryption is IPsec with known operational issues.
- **Tailscale/Headscale, Nebula:** extra moving parts and coordination servers for what the control
  plane already knows.
- **Custom DNS server per node:** more powerful (UDP, all ports) but needs DNS configuration in every
  container; the proxy approach works with Docker's built-in DNS unchanged.
- **Routing everything through the control plane:** a bottleneck and a single point of failure for data.

## Consequences

- Nodes need UDP 51820 open between each other (the installer opens it).
- Only TCP works across nodes; UDP services must run on the same node as their clients.
- Environment networks created before this change keep their old subnet on node 1 until the service is
  redeployed; the agent recreates such networks in place when it detects a mismatch.
