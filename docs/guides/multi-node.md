# Running Servera on several servers

Start with one server; add more whenever you need capacity or want to separate workloads. Design
details: [ADR 0011](../adr/0011-multi-node.md).

## Adding a node

1. Prepare a fresh Ubuntu 24.04/26.04 server. It needs:
   - UDP **51820** reachable from your other Servera servers (the encrypted mesh),
   - TCP 80/443 if you want it to serve traffic directly.
2. Dashboard → **Nodes → Add node**. Copy the join command (the token is shown once).
3. Run it on the new server:
   ```bash
   curl -fsSL https://servera.example.com/install.sh -o install.sh && \
     sudo bash install.sh --join https://servera.example.com --node-token srvnode_...
   ```
4. The node appears as online within a minute. All nodes connect to each other over WireGuard
   automatically.

If you reinstall a node's server, use **New join token** in its menu and run the installer again.

## How work is placed

- New services go to the online node with the most free memory.
- A service stays on its node across deployments.
- A service with a volume (databases) always runs on the node holding its volume.
- A **cordoned** node keeps its services but receives no new ones.
- The **replicas** of a service without a volume go to different nodes: the second replica to the
  least loaded node that runs none yet, and so on; nodes are shared only when there are more replicas
  than nodes. The deploy log, the service's Overview (Replicas) and its Deployments tab say where
  each one runs. A service with a volume runs one replica.

## Services on different nodes

Services of an environment keep finding each other by their private names
(`postgres`, `postgres.servera.internal`, `postgres.railway.internal`) wherever they run. Between
nodes, traffic goes through the WireGuard mesh. On every node, each service's address holder owns its
names and forwards to its replicas wherever they run ([ADR 0028](../adr/0028-stable-service-addresses.md)),
so moving a service to another node changes nothing for its clients: same name, same address. TCP
and UDP both work across nodes.

Projects stay isolated across nodes too: a node accepts mesh traffic into an environment's network only
from the same environment on other nodes.

## Domains

Every node's edge proxy serves every domain and forwards to the nodes running the service's replicas.
Point DNS at any node, or at several for redundancy: a domain whose records all point at one node is
down while that node is, wherever its service runs.

## Images on several nodes

A service built on one node has its image copied to a second node over the mesh, so the image
survives the loss of the node that built it and a move does not need to build again. The receiver
loads a copy only after its SHA-256 matches the sender's. The deploy log says where the copy went;
a copy that fails is a warning and does not affect the deployment. Images from registries are not
copied: each node pulls them by digest. Design: [ADR 0031](../adr/0031-surviving-a-node-loss.md).

## Disk: old images

Every deploy of a service Servera builds leaves an image, and with several servers a copy on a
second one. Every 6 hours each server removes the built images no longer needed: it keeps those of
deployments that run or are on their way, anything younger than 24 hours
(`SERVERA_IMAGE_GC_MIN_AGE`), and the last three deployments of each service that went live. An
image a container uses, even a stopped one, is never removed; images pulled from registries and
Servera's own images are not touched. `POST /api/v1/system/image-gc` (installation owner) runs it
now and says what each server freed.

## Moving a service

Service → Settings → **Node → Move to…**

- **Without a volume:** the live deployment runs again on the target node, unchanged: its image is
  copied there over the mesh (nothing is rebuilt) and settings you have not deployed yet stay
  pending. Traffic switches without downtime. If no online node holds the image, the same commit or
  upload is built again on the target.
- **With a volume:** a backup is taken (databases), the service stops, the volume is streamed directly to
  the target node over the mesh, checked with SHA-256, and the service starts there. If anything fails,
  the service restarts on its old node with its untouched volume. The old copy stays on the previous
  node for a day, so moving back within it overwrites that copy, and is then removed
  ([ADR 0039](../adr/0039-removing-deleted-volumes.md)).

Downtime for a database move is the time to copy its volume.

## When a server is lost

Design: [ADR 0031](../adr/0031-surviving-a-node-loss.md).

1. **After about 45 seconds** of silence (a server that lost power never closes its connection),
   the control plane treats the node as disconnected. From **15 seconds** of silence its replicas
   already receive no traffic where the service has replicas on other nodes; requests sent to them
   in those first seconds can fail.
2. **After 3 minutes** disconnected (`SERVERA_NODE_LOST_AFTER` in `/opt/servera/.env`, at least
   `30s`; `off` turns this off), the node is **lost**. Every service without a volume that ran on it
   runs again on the nodes that are left: the same image (from the copy another node keeps) and the
   same settings, nothing rebuilt. A notification lists what moved where.
3. **Services with a volume stay**: their data is on that node. The notification names them; bring
   the node back, or restore their latest backup into the service on another node.
4. **When the node comes back**, it removes its old copies of the services that moved. Nothing moves
   back on its own: move services back when you want them there.

Nothing is moved while a node is being upgraded from Settings → Updates, or in the first minutes
after the control plane starts. If the node running the control plane is lost, nothing can be
decided: the other nodes keep running their services until it is back.

## Maintenance: draining a node

Nodes → node menu → **Drain**: the node is cordoned and every service without a volume is redeployed on
other nodes. Services with volumes are listed; move them one by one (or leave them during a short
maintenance). **Uncordon** when the node is back.

A node can be removed once it runs no services and holds no volumes.

## Testing locally

```bash
scripts/dev-node.sh up        # adds a simulated second node (Docker-in-Docker) to the dev stack
scripts/multinode-test.sh     # cross-node routing, private names, isolation, volume move, drain
scripts/image-copy-test.sh    # image copies, moves and drains without rebuilding
scripts/replica-spread-test.sh  # replicas on both nodes, by domain and private name, restart, drain
scripts/node-loss-test.sh     # node 2 loses power under load; what keeps answering, what moves
scripts/image-gc-test.sh      # old built images removed on both nodes; what must stay, stays
scripts/volume-gc-test.sh     # deleted volumes and moved copies removed a day later; live ones stay
scripts/dev-node.sh down      # removes it
NODE_NAME=node3 scripts/dev-node.sh up   # a third node, for automatic takeover (ADR 0033)
scripts/takeover-test.sh      # automatic takeover on three nodes
```

The servers reach each other on their mesh addresses (volume and image transfers, the voters of
automatic takeover): the mesh firewall lets the other servers' mesh addresses in, also through a
host firewall such as the installer's ufw, and nothing else from the mesh.

After rebuilding `servera-server` locally, run `scripts/dev-node.sh up` again: the simulated node connects
to the server container's address, which changes when the container is recreated.
