# 0031. Surviving the loss of a node

- **Status:** Accepted; step 1 built
- **Date:** 2026-12-09

## Context

An installation can run on several servers ([ADR 0011](0011-multi-node.md)): services are placed on
the node with the most free memory, find each other by name across the mesh, and every node's edge
serves every domain. That gives capacity and separation, not resilience:

- **Every replica of a service runs on one node.** A deployment has one `node_id`; the planner
  starts all of its replicas there. `numReplicas: 3` survives a crashing container, not a lost
  server.
- **A lost node takes its services down until someone acts.** Servera raises "node offline" and
  nothing else. Draining needs the node's agent; moving a stateless service rebuilds it.
- **Images live only where they were built.** Builds run on the node a service is placed on, and
  there is no registry between nodes. Moving a stateless service therefore *rebuilds* it on the
  target, from the branch's newest commit and the service's current settings, which is slower than
  it needs to be (minutes for a large app), can change what runs, and is impossible when the
  source is gone (a lost node's upload cache, a deleted commit).
- **A disconnected node's workloads stay in the routing tables.** The hub keeps a node's last
  status after it disconnects, so other nodes' edges and address holders keep sending traffic to
  its replicas' addresses for as long as it is gone.

Railway spreads replicas across machines and runs highly available Postgres; Dokploy added an HA
mode for stateless apps on 2026-12-04 (replicas across Swarm nodes, but ingress still on one
manager). The self-hosted audience mostly runs one large server, where none of this matters; the
ones who add a second server do it to stop worrying about the first one dying.

## Decision

Three steps, each shipped and tested on its own. This ADR covers the first; database high
availability (step 2) and replica autoscaling (step 3) get their own ADRs.

**Step 1: stateless services survive the loss of a node.**

### 1. Image copies between nodes

A deployment's image is copied to every node that runs one of its replicas, and to one more node
when the installation has two or more, so a copy survives the loss of the node that built it.

- **How:** the agent that has the image streams it to the target agent over the mesh
  (`docker save` → `docker load`), with the volume transfer's framing: a one-time token, a raw TCP
  connection to the target's mesh address, SHA-256 checked by the receiver before it reports OK.
  The image is loaded under its existing name, so the workload definition does not change.
- **Images from registries** (`postgres:18`, `nginx@sha256:…`) are not copied: each node pulls them
  by digest, as today.
- **Where the copies are** is recorded per deployment (`deployment_images`: deployment, node,
  state). The planner only places a replica on a node that holds the image; placing it elsewhere
  first copies it there.
- **A move of a stateless service** reuses the running image instead of rebuilding (it was a
  rebuild because there was no other way).

*Alternative: an internal OCI registry on the control-plane node.* It would deduplicate layers and is
the standard tool, but it adds a service with its own storage, authentication (workloads share the
mesh, and an image can hold build-time secrets) and garbage collection, and Docker only pulls over
plain HTTP from a registry listed in each daemon's `insecure-registries`, which means editing
`daemon.json` and restarting Docker on every node. Node-to-node copies reuse a mechanism that is
already tested, need no daemon change and no new service. Revisit when image transfers become a
measurable cost (layer deduplication) or when nodes are many.

### 2. Replicas spread across nodes

When a service has two or more replicas and the installation two or more schedulable nodes,
replicas are placed on different nodes (anti-affinity), each on the node with the most free memory
among those not already running one, falling back to sharing a node when there are more replicas
than nodes.

- Placement is recorded per replica (`deployments.replica_nodes`, the node of each replica; empty
  when they all run on the deployment's node, which is every case on one node). A deployment's
  `node_id` stays the node of replica 0, so everything that addresses "the" node of a deployment
  (exec, TCP proxies) keeps working; restart, the last container logs of a failed deployment, drains
  and node removal go through every replica's node. Health, metrics and HTTP logs already read every
  node's reports.
- Placement happens after the build, before the containers start: the image is copied to each
  chosen node first, and a node it cannot be copied to gives its replica back to the deployment's
  node.
- Services with a volume keep one replica on the volume's node, as today.
- Address holders and edges already reach replicas on other nodes by their mesh addresses (ADR
  0028); nothing changes there.

### 3. Automatic recovery from a lost node

**Noticing.** An agent reports its status every 5 seconds. The control plane drops the connection of
one silent for 45 seconds: a server that lost power never closes its TCP connection, and the kernel
takes about 15 minutes to give up on it, so before this a dead node looked online (and the "node
offline" alert came late or not at all). A live agent reconnects at once.

**Unrouting.** A node silent for 15 seconds stops receiving traffic: its replicas' addresses leave
every edge and address holder, for every deployment that has a replica on a node still heard from.
A deployment with no such replica keeps them all: a wrong guess must never leave a service without a
target. Edges also retry on the next replica (round robin) with a 1-second dial timeout. Requests
already sent to the dead node's replica in the first seconds can still fail; nothing answers them.

**Recovery.** A node is **lost** when its agent has been disconnected for `SERVERA_NODE_LOST_AFTER`
(default 3 minutes; `off` disables it) while the control plane itself has been up for at least that
long. Then:

1. Nothing more for routing: its replicas left the tables when it went silent.
2. Every stateless service (no volume; cron services included) with a replica on it runs again: a
   new deployment with trigger `recover` runs the same image and settings, placed on the nodes that
   are left (the deployment's own node, or the least loaded one when that was the lost node). The
   image comes from a node holding a copy; nothing is rebuilt unless no node holds one, and then
   from the same commit or upload. One attempt per service per loss, so a recovery that fails does
   not create a deployment on every check. When the new deployment is live, the old one is retired,
   crashed or not.
3. A service with a volume is not moved: its data is on the lost node. It is reported, with the
   way back: restore its latest backup into the service on another node (point-in-time for
   Postgres). Step 2 removes this case for Postgres.
4. A notification says what was moved where and what could not be.

When the node comes back, it receives a desired state without the retired deployments and removes
their containers (the agent removes every workload it is not asked to run). Its volumes and their
services are untouched, and nothing moves back on its own.

**What does not trigger recovery:**

- a node being upgraded (Settings → Updates upgrades nodes one at a time; that node is skipped
  until its upgrade ends), a drained node, a node removed by an admin;
- the control plane's own restart: every agent reconnects within seconds, and the clock starts
  only when the control plane has been up for the whole window;
- losing the control-plane node: nothing can decide anything. The other nodes keep running their
  workloads with their last desired state, and nothing is moved until it is back.

## Failure modes considered

| Situation | What happens | Why it is acceptable, or how it is handled |
|---|---|---|
| Node only cut off from the control plane, still serving (partition) | After the window, its stateless replicas also run elsewhere; both serve until it reconnects and removes its copies | Stateless HTTP services tolerate a duplicate for minutes. Workers consuming a queue may process concurrently, as with any two replicas. Services with a volume never get a second copy, so no data directory is opened twice |
| Node flaps (disconnects and reconnects repeatedly) | Recovery runs only after a continuous window; a reconnect resets it | The window is longer than an agent restart or an upgrade's reconnect |
| No other node has room | Replicas are placed anyway on the least loaded node, and the notification says memory is short | Running degraded beats not running; the person decides |
| The image exists only on the lost node (first deploy, copy still running) | Recovery rebuilds from the deployment's exact source (commit or upload), never from the branch head | The same code runs; it takes the build's time |
| Two nodes lost at once | Each lost node is recovered independently from the copies that survive | Copies go to two nodes; losing both loses the copy and falls back to the rebuild above |
| Control plane restarts during a recovery | Placement is in the database before it is pushed; the next start continues from it | Desired state is always computed from the database |
| DNS of a domain points only at the lost node | The domain stays unreachable even though the service runs elsewhere | Documented: point DNS at several nodes or a load balancer. The dashboard warns when every record points at one node |

## Consequences

- With one node, nothing changes: no image is copied, the replica table holds one node, recovery
  has nowhere to go. Single-node installations run exactly the code paths they run today, which
  the tests assert.
- With two or more nodes, every build costs one image transfer over the mesh (a few seconds per
  hundred megabytes on a server network) and the disk of one extra copy. Image garbage collection,
  which no node did, became necessary: every 6 hours the control plane sends each node the built
  images to keep (those of deployments that run or are on their way, anything younger than
  `SERVERA_IMAGE_GC_MIN_AGE`, 24 hours by default, and each service's last three live deployments),
  and the node removes its other built images unless a container, even a stopped one, uses them. An
  empty list removes nothing: a control plane that lost track must not empty a node.
- Moving a stateless service no longer rebuilds it.
- `scripts/node-loss-test.sh` freezes a node (`docker pause`: agent, containers and WireGuard stop,
  connections stay open) under constant load. Measured on the dev stack with a 40-second window: the
  loss is noticed after 45 s; a three-replica service answered 256 of 259 requests (the 3 failures
  were sent in the first 18 s, before the node was unrouted, none after); its private name answered
  30 of 30 after unrouting; a single-replica service answered again on the other node 93 s after
  the loss, from its image copy; Postgres on the lost node was reported and left; the node, back,
  removed its old copies and moved nothing back. `scripts/replica-spread-test.sh`,
  `scripts/image-copy-test.sh`, `scripts/multinode-test.sh` and `scripts/client-matrix-test.sh`
  pass on the same code.
