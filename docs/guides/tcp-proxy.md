# TCP proxies: public ports for databases and non-HTTP services

HTTP services get domains through the edge. Everything else (a database you want to open from
your laptop, a game server, an MQTT broker) can get a **TCP proxy**: a public port on the node that
runs the service, forwarded to a port inside the service. This is Railway's TCP proxy, with the
same variables.

## Create one

Dashboard: service → Settings → **TCP proxy** → *Enable public access* (databases) or *Add TCP
proxy* (other services, enter the port the service listens on).

```bash
servera tcp-proxy create -s Postgres            # databases: their own port by default
servera tcp-proxy create -s mqtt --port 1883
servera tcp-proxy list -s Postgres              # tcp.apps.example.com:24817 → 5432
servera tcp-proxy delete 24817 -s Postgres -y
```

MCP: `create-tcp-proxy`, `list-tcp-proxies`, `delete-tcp-proxy`.

Public ports come from `SERVERA_TCP_PROXY_PORTS` (default `20000-29999`) and are unique across
the installation, so a proxy keeps its port when the service moves to another node.

## Address and variables

| Variable (on the proxied service) | Value |
|---|---|
| `SERVERA_TCP_PROXY_DOMAIN` (`RAILWAY_TCP_PROXY_DOMAIN`) | host to connect to |
| `SERVERA_TCP_PROXY_PORT` (`RAILWAY_TCP_PROXY_PORT`) | public port |
| `SERVERA_TCP_APPLICATION_PORT` (`RAILWAY_TCP_APPLICATION_PORT`) | port inside the service |

The host is `SERVERA_TCP_PROXY_DOMAIN` of the server configuration (default `tcp.<base domain>`,
which the wildcard DNS record already covers) when the service runs on the control-plane node, and
the node's public address when it runs on another node. Databases also get a ready-made connection
string while they have a proxy, named as in Railway's templates: `DATABASE_PUBLIC_URL` (Postgres),
`MYSQL_PUBLIC_URL`, `REDIS_PUBLIC_URL`, `MONGO_PUBLIC_URL`. It is removed with the proxy unless you
edited it. Services that reference these variables pick up changes on their next deployment.

Railway projects imported with their TCP proxies get new proxies automatically; their
`DATABASE_PUBLIC_URL` keeps working because the `RAILWAY_TCP_PROXY_*` names resolve. Clients
outside Servera must switch to the new host and port.

## How it works

The agent on the node that runs the service starts a small proxy container
(`srv-tcp-<service>-<port>`, the agent image running `servera-agent proxy`). It publishes the
public port through Docker's default bridge and joins the service's environment network only to
dial the service by its private name, so it follows replicas and redeploys and never exposes the
environment network itself; the mesh firewall keeps container ranges closed to outside traffic.
With several replicas, connections are spread by Docker's DNS round-robin.

## Security

A TCP proxy makes the service reachable from the whole internet. For databases that means anyone
who has the password can connect: the generated passwords are long and random, keep them that way,
and remove the proxy when you no longer need it. Prefer `servera connect` (a shell inside the
container, no open port) for one-off queries. Traffic is not encrypted by the proxy; Postgres,
MySQL and MongoDB clients can still negotiate TLS if the database is configured for it.

The installer opens the default range in `ufw`; Docker-published ports bypass `ufw` in any case,
so a cloud firewall in front of the server is the place to restrict source addresses.
