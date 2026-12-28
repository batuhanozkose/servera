# 0072. Internal security review before 1.0

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

1.0 asked for a security review and its findings fixed. Before an outside firm looks at Servera, the
code was reviewed internally along four lines: authentication and authorization, the dashboard and
the edge, the agent and its node protocol, and outbound requests and secrets. Each finding was
checked against the code, and the real ones were reproduced in a test that fails without its fix.

This record keeps what was decided, so later changes do not undo it. An external review stays
welcome; since 2026-12-25 1.0 no longer waits for one ([roadmap](../ROADMAP.md)).

## Decisions

### Sign-in and redirects

1. **A protected domain's host is a hostname.** The edge's check and the dashboard's sign-in link
   take the host from a header or a query, and the wildcard lookup (ADR 0061) matched it on its
   parent labels: `evil%2ecom/.apps.example.com` found `*.apps.example.com`, and the grant's
   redirect then went to `evil.com`. `DomainByHost` looks nothing up that is not a hostname, and a
   wildcard covers one label made of letters, digits and hyphens.
2. **A redirect after signing in is a path of the same host.** Paths with a control character
   (browsers drop tabs and newlines, so `/\t/evil` is `//evil`) or a backslash are refused, and the
   rest must parse without a scheme or host. The dashboard checks its `redirect` the same way.
3. **Public routes that change state check the Origin**, as signed-in ones do: signing in or out,
   setup, accepting an invitation. A form on another site can post a `text/plain` body that is JSON,
   and would sign the visitor in to the attacker's account (login CSRF). Requests without an Origin
   (the CLI, webhooks) are unaffected.
4. **Sign-in providers are changed from the dashboard only.** An API token of an administrator could
   add an OpenID provider that vouches for any address, and sign in as anyone. A paired app may
   once it confirms the password ([ADR 0079](0079-paired-apps-confirm-the-password.md)).
5. **A provider never opens an account with two-step sign-in, or an administrator's, by address.**
   ADR 0065 leaves the second step to the provider, so linking such an account by e-mail would skip
   it. Its owner connects the provider from Settings → Account while signed in, and only an identity
   with the account's own address is linked. Other accounts are linked by address as before.
6. **Tokens made in a provider's session expire within 30 days**, `servera login` included: someone
   the provider shuts out loses the session within a day (ADR 0065), and a token without an expiry
   would have kept them in.
7. **The server-side recovery revokes API tokens.** `servera-server account reset-password` and
   `reset-two-step` are for an account someone else may hold; ending its sessions left the tokens
   made from them.

### Databases

8. **A command run in a database's container is an admin's**, as its image and start command
   already were (ADR 0042): the health check command, the pre-deploy command and the cron schedule.
   Each runs as the database's superuser, beside its files. Since 2026-12-29 the same holds for the
   variables a shell or a program loader takes code from (`BASH_ENV`, `LD_PRELOAD`, `PATH` and their
   kind), set by hand or copied from another environment, and for repeating a deployment that ran
   another image than the last one that went live: it is an image update undone.
9. **The data browser's read-only mode is a boundary.** It is what members have, and it connects as
   the superuser. PostgreSQL lets `DO` and `COPY … TO PROGRAM` run in a read-only transaction, so
   read-only runs only statements that read (`SELECT`, `WITH`, `EXPLAIN`, `SHOW`, `TABLE`,
   `VALUES`), as MySQL's already did. mongosh runs JavaScript with Node's `require`, so a read-only
   MongoDB request is a query and nothing else: `db`, its collections, read and cursor methods, and
   values; any other word is refused. Valkey's container commands (`CONFIG`, `ACL`) carry no flags of
   their own, so the subcommand's flags decide. Since 2026-12-24 a read-only query also runs as a login
   that can only read ([ADR 0119](0119-a-login-that-can-only-read.md)). Since 2026-12-29 a script with
   a zero byte never reaches `psql`, which drops the rest of a line after one, the closing quote with
   it. The grid still reads as the superuser, to show and change every table, so it opens no system
   schema: those are for a query, which the reader's rights hold.

### Agent

10. **A function's checkout is read inside it.** A repository could hold a symbolic link out of the
    checkout (`host → /var/lib/servera`), and a function's root folder through it; links that leave
    the checkout are removed and the root folder is resolved inside it, as builds already did
    (ADR 0016).

    **Planning a build runs nothing of the source's and reads nothing outside it** (2026-12-29).
    Railpack plans in the agent's process, beside the Docker socket. It asks mise for versions, and a
    package's name could carry options, whose templates run commands. A package's name is now a name
    and nothing else, and mise always runs in its safe mode, through a script in the place where
    Railpack keeps it. The two variables that name a file (`RAILPACK_CONFIG_FILE`,
    `RAILPACK_SHELL_SCRIPT`) stay inside the repository. Planning in a process of its own, without the
    socket, is the stronger wall and comes after 1.0.

11. **A node speaks for what runs on it.** A node's token lets its agent report workload states,
    addresses and logs; a stolen one could mark other nodes' deployments crashed, give their
    replicas its own addresses (where every other node's proxies would send their traffic) or write
    logs into other projects. An address in another node's range of environment subnets
    (`10.<128+mesh index>.0.0/16`) is dropped, so no node can name another's replicas. A report
    marks crashed or recovered only deployments placed on the node, or that its last report was
    already heard for (not merely named: until 2026-12-29 naming one twice was enough), and a log line counts only for those, with the service and environment of its deployment,
    not what the line says. Filtering the routes by placement too was tried and dropped: a replica
    moved away keeps serving where it was until its replacement is up, and reports that ran ahead
    of the database cost a request in a hundred during a drain.
    Since 2026-12-29 everything that decides or shows a deployment's state goes by the same rule: whether
    it goes live, whether the version before has stopped, its alerts and measurements. Until then a server
    could end a deployment on its way elsewhere, or have it go live, with one report.

    What this leaves: a server that was taken over can still offer itself as a replica of a
    deployment whose id it knows, and get a part of its requests.
12. **A node's mesh key is a WireGuard key, and its own.** It must decode to 32 bytes, its endpoint
    must be a host and port, and no other node may have it; it goes into every peer list.
13. **One-off containers have the workload's limits**: a pre-deploy command or a cron run gets
    `NET_RAW` dropped, the process limit and the service's CPU limit, as its long-running
    containers do.

### Network

- **Only environments and Servera's own containers leave over the mesh** (2026-12-29). Docker replaces a
  build step's address by the server's own, which the other servers take for its edge, and the edge may
  reach every service with a domain. The metadata service is closed to the networks where builds and
  functions are prepared too, wherever Docker put them; a name server at a link-local address stays open.

### Outbound requests and mail

14. **`SERVERA_ALLOW_PRIVATE_DESTINATIONS` reaches what it names**: webhooks, notification
    channels and Git polling, and the release feed the operator configured. A compose file's URL
    (which any member gives) and registries never reach a private network. A client that follows redirects never goes from
    `https` to `http`.
15. **An unsigned webhook is refused before its body is read**, and mail headers lose every control
    character, not only newlines.

### Looked at and kept

- Release images may come from any registry the release names: only an administrator, with the
  password and code, starts an upgrade, and the list comes from the release Servera checks. Forks
  and mirrors publish their own.
- OpenID discovery reaches the issuer an administrator typed, on the network it is on: an
  identity provider on the local network is common.
- The client address behind a proxy in front of the edge is the edge's last hop; a header of the
  edge's own is planned with the next edge change.
- A function's preparation runs on Docker's default network, without access to environments; a
  network of its own is planned with the functions runtime's next change.

## Consequences

- Administrators who signed in through a provider by address keep their link; new ones connect it
  from their account. The refusal says how.
- A Valkey command whose subcommand is unknown is checked by its parent's flags, and the server
  then refuses it as unknown.
- A MongoDB read-only request that used other JavaScript (a variable, a loop) needs Allow Writes,
  which is an admin's.
- Further findings of this review, and of the external one, are added here as they are fixed.
