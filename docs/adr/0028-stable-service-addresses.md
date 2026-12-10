# 0028. Every service has one stable private address

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

Apps reach a database or another service by its private name (`postgres.railway.internal`,
`redis.servera.internal`). Docker's embedded DNS answered that name with the address of the
container that ran the service, so the name and the address followed the container:

- **A restart, redeploy or rebuild made the name disappear.** A service with a volume stops its
  container before the next one starts (two database processes must never open one data
  directory). For that moment, from under a second for a restart to several seconds for a
  redeploy, the name did not exist. Docker's DNS then asks the upstream resolver, which answers
  NXDOMAIN with a negative TTL. A resolver that honours it (c-ares in Bun, Node's `dns.resolve`
  and Envoy, systemd-resolved, dnsmasq, nginx's `resolver`) keeps "no such host" for that long:
  on a staging server Bun 1.3 kept failing for more than 150 s after the database was back, while
  a new process resolved the name at once. Docker Desktop's upstream sends no negative TTL, which
  is why development never showed it.
- **The address changed with the container.** Clients that keep an address for the life of the
  process (nginx's upstreams, some JVM settings, connection pools of resolved addresses) kept
  dialling a container that no longer existed. Handing the address over to the next container
  (done since the first staging incident) is best effort: another container can take the address
  in between, and a restart policy or a daemon restart can change it.
- **Remote services had the same gap.** A service on another node was reachable through a proxy
  container holding its names. The proxy was recreated whenever its target or the agent's image
  changed, and the names disappeared for that moment on every node.

Measured with `scripts/client-matrix-test.sh` (long-running clients in Node, Bun, Python, Go and
Java with their common Postgres and Redis libraries, nginx, and a resolver that asks the
network's DNS every 50 ms): the names failed to resolve during every redeploy, restart and rebuild.

## Decision

1. **An address holder per service and node.** Each app and database of an environment gets,
   from the moment it is created, on every node where the environment has a network, a small container
   (`srv-addr-<service>-<env>`) on that network. It owns the service's names and an address taken
   from the top of the subnet and pinned for its life, so it keeps the address when Docker or the
   node restarts. Its name therefore resolves before the service first starts: an app created beside
   a new database never sees "no such host" for it, which a caching resolver would keep. It runs a
   sleep from the agent's image, with `NET_ADMIN` only, a read-only root
   filesystem and a tmpfs for iptables' lock. It is replaced only when the service's names or its
   network change, and removed when the service is deleted.
2. **Forwarding in the kernel.** Inside the holder's network namespace, every TCP and UDP
   connection arriving for the service is DNATed to the replicas that serve it now and
   MASQUERADEd, so the replies come back through the holder: every port and protocol, no copy in
   user space. Several replicas share connections at random. The rules live in Servera's own
   chains and are swapped atomically with `iptables-restore`; conntrack entries of a target that
   went away are deleted, found by their reply source (the target; their original destination is
   the holder's own address, which a lookup by destination matched until 2026-12-10, so none was),
   and the next packet of such a connection reaches a live target and is reset.
3. **Targets, not names, change.** The replicas of the live deployment serve; a deploying one
   serves only while nothing is live (a service with a volume between its old container stopping
   and its new one starting). Before a container is stopped or replaced, the holder stops sending
   to it; with no target, the holder's own kernel refuses a connection at once, and the client's
   retry reaches the same address. Replicas on other nodes are targeted by their mesh address,
   which replaces the remote-service proxies.
4. **The guarantee, and its limits.** On a node, a service's name resolves for as long as the
   service exists, always to the same address. In-flight connections end when a single instance
   restarts; that cannot be avoided without a second instance (high availability). The address
   changes only if the environment's network is recreated, which happens when a node first joins
   a mesh and its networks take routable subnets.
5. **Migration without a restart.** Containers made before holders keep their names until their
   next deploy (the hash that decides when a container is replaced still covers its names); until
   then a name resolves to the container and to the holder, and both reach the container. The
   handover of a volume service's container address stays, for clients that cached it before the
   holder existed.

## Alternatives considered

- **A user-space proxy in front of each service.** It could hold new connections during the gap
  instead of refusing them, but it forwards only the ports it knows, copies every byte through a
  process, and the proxy itself has to be replaced on upgrades: the gap returns.
- **A temporary alias during deploys.** A container that takes the names only while the service
  restarts closes the DNS gap, but a client that resolves during it caches the temporary address,
  which disappears afterwards.
- **Servera's own DNS server.** It could answer with a stable record, but the record still needs an
  address that does not move, and replacing Docker's DNS on every network adds a component that
  must never fail.
- **Pinning the workload's address only.** It keeps the address but not the name: the gap stays.

## Consequences

- One more container per service and node, idle except for the kernel's forwarding. Connections to
  a service pass through conntrack in the holder's namespace.
- A database sees the holder's address as the client address of private connections (in
  `pg_stat_activity` and its logs). Public TCP proxies and the edge reach replicas as before.
- `scripts/client-matrix-test.sh` is the check for any change to how services start, stop, move or
  are addressed: no name may fail to resolve, and every client must recover on its own.
