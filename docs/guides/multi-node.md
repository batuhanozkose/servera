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

Every node's edge proxy serves every domain and forwards to the node running the service. Point DNS at
any node, or at several for redundancy.

## Images on several nodes

A service built on one node has its image copied to a second node over the mesh, so the image
survives the loss of the node that built it and a move does not need to build again. The receiver
loads a copy only after its SHA-256 matches the sender's. The deploy log says where the copy went;
a copy that fails is a warning and does not affect the deployment. Images from registries are not
copied: each node pulls them by digest. Design: [ADR 0031](../adr/0031-surviving-a-node-loss.md).

## Moving a service

Service → Settings → **Node → Move to…**

- **Without a volume:** the live deployment runs again on the target node, unchanged: its image is
  copied there over the mesh (nothing is rebuilt) and settings you have not deployed yet stay
  pending. Traffic switches without downtime. If no online node holds the image, the same commit or
  upload is built again on the target.
- **With a volume:** a backup is taken (databases), the service stops, the volume is streamed directly to
  the target node over the mesh, checked with SHA-256, and the service starts there. If anything fails,
  the service restarts on its old node with its untouched volume. The old copy stays on the previous
  node; moving back later overwrites that stale copy.

Downtime for a database move is the time to copy its volume.

## Maintenance: draining a node

Nodes → node menu → **Drain**: the node is cordoned and every service without a volume is redeployed on
other nodes. Services with volumes are listed; move them one by one (or leave them during a short
maintenance). **Uncordon** when the node is back.

A node can be removed once it runs no services and holds no volumes.

## Testing locally

```bash
scripts/dev-node.sh up        # adds a simulated second node (Docker-in-Docker) to the dev stack
scripts/multinode-test.sh     # cross-node routing, private names, isolation, volume move, drain
scripts/dev-node.sh down      # removes it
```

After rebuilding `servera-server` locally, run `scripts/dev-node.sh up` again: the simulated node connects
to the server container's address, which changes when the container is recreated.
