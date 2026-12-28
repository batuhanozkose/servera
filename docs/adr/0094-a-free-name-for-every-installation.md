# 0094. A free name for every installation

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0061 Wildcard domains](0061-wildcard-domains.md)

## Context

Servera needs two names before it installs: one for the dashboard, one under which apps get theirs.
Someone with a new server and only its address has neither, and the first thing they meet is a
question they cannot answer. Serving by IP address alone does not work: passkeys need a name, and
every app needs its own address.

Services that put the address in the name (sslip.io, nip.io, traefik.me) answer without sign-up, and
other self-hosted platforms start there. They are not on the Public Suffix List (checked
2026-12-21): every user shares one registered domain, so Let's Encrypt's 50 new certificates a week
are shared with the world, and any site under the name can set cookies for all of it. They are also
someone else's service, which Servera's users would depend on without knowing.

A name under `servera.build` would put the project's own domain behind its users' content: the
installer (`get.servera.build`), the documentation, the site and the push relay would go down with
it if a blocklist or the registrar acted on one abusive app. Hosts keep user content apart for this
reason (`vercel.app`, `up.railway.app`, `netlify.app`, `github.io`).

## Decision

1. **`servera.run`, a domain for installations only.** An installation may claim a name of five
   letters and digits, `k7f3q.servera.run`: the dashboard answers at that name and apps at
   `<service>-<project>.k7f3q.servera.run`. Two DNS records per name, `k7f3q` and `*.k7f3q`, both
   to the installation's address, DNS-only: traffic never passes through the project. Nothing else
   is served under `servera.run` but its own page.
2. **The names service** (`cmd/servera-names`, in this repository) runs on the project's own
   installation at `names.servera.build` and keeps the records through Cloudflare's API with a token
   that edits only `servera.run`'s DNS (kept as a sealed variable there, never in the repository):
   - **Claim** gives a name and a key. The records point at the address the request came from, never
     one the caller names, so nobody can point a name at someone else's server. Claims are limited
     per address.
   - **Renew** (the control plane, daily, with the key) keeps the name and follows a changed
     address, again only the caller's own. A name not renewed for 30 days is released and its
     records removed.
   - **Certificate challenge**: the acme-dns protocol (`POST /update` with the name's key) sets
     `_acme-challenge.k7f3q.servera.run`, so the edge gets one wildcard certificate per installation
     with Caddy's acme-dns module. Let's Encrypt's limit then counts new installations (renewals are
     exempt), not apps.
   - **Release** when the installation moves to its own domain.
   - The project can **suspend** a name: its records go and renewals are refused.
   The service's address is a setting (`SERVERA_NAMES_URL`), so anyone can run their own.
3. **Responsibility.** `servera.run` carries the terms of use, how to report abuse, `abuse@` and
   `security@` mailboxes, and `/.well-known/security.txt`. Reports are answered and acted on.
4. **What is kept:** the name, its address, its key's hash, when it was claimed and last renewed.
   Claiming is a choice the installer offers when no domain is given; the dashboard says the name is
   Servera's and that a domain of one's own replaces it in Settings.
5. **Cookies.** The dashboard's session cookie is `__Host-` over HTTPS, which no other name can set
   or overwrite; an installation's apps are under its own name and belong to the same owner.
6. **The Public Suffix List later.** Its maintainers decline new and small projects (thousands of
   users are expected) and entries that work around a third party's limits. The entry (`servera.run`)
   is requested once thousands of installations use names, on the grounds above: names held by
   parties who do not trust each other. The page, mailboxes and `security.txt` it requires are in
   place from the start; the domain is registered for three years and renews itself.

## Implementation notes

- A name follows each address family apart: a renewal over IPv4 sets its A records, over IPv6 its
  AAAA records; the control plane renews over both. A family not renewed for three days while the
  other is goes.
- Limits: three claims a day and five names held per address (IPv6: per /64 network), twelve challenges an hour per name.
  Challenge records go after an hour. A name is never handed out twice.
- The edge image (`2.11.9-3`) has caddy-dns/acmedns. The control plane's edge gets the name's
  certificate, for the name and `*.name`, with DNS challenges only; hosts it covers get no
  certificate on demand. An edge without the module falls back to one certificate per host, and
  says so.
- The name is released once the installation has moved to its own domain and retired the old
  names (ADR 0095).
- When the home moves to another server ([ADR 0115](0115-moving-the-home.md), added 2026-12-23), the name
  keeps the installation's **term**. Every call to `/v1` may say it in `X-Servera-Term` (none is 0). The
  highest one said with the right key is stored; a call with a lower one changes nothing and is answered
  with 409 and `"code": "moved"`. The edge's `/update` has no term.
- Two calls, both without a body, turn a name that is held (ADR 0099) or published (ADR 0113) into one with
  an address:
  - `POST /v1/prepare` allows certificate challenges for 24 hours (`{"until": …, "address": …}`, the address
    being the one the caller is seen from) and changes no record.
  - `POST /v1/point` makes the name lead to the caller, as a renewal does, and ends its being held. It is
    asked over IPv4 and over IPv6 apart. The CNAMEs go and the addresses come in one request to
    Cloudflare's batch endpoint, all of it or nothing, because a name without records leads to `127.0.0.1`.
    Cloudflare passes a batch on to its own servers record by record, so a moment's gap at one of them is
    possible.
  - What is wanted is stored before Cloudflare is asked. A call that was cut off is finished by the next
    one, by a renewal, or by the sweep, which runs every ten minutes; so is a new address on a renewal.
  - Both are refused with 429 while twenty other names claimed from the same address have records, the
    limit publishing has. A prepared name counts as one that has them until its 24 hours are over: names
    that come later do not take its place while its home moves.
- One change is made at a time, under a lock in the service's PostgreSQL database.
  `servera-names suspend` is a process of its own, and waits for what the running service has begun.

## Alternatives considered

- **sslip.io and the like:** see the context; the shared certificate limit alone breaks installs at
  scale.
- **A name of our own DNS server:** a domain on Cloudflare's registrar must keep Cloudflare's
  nameservers, so it would serve a delegated zone (`k7f3q.i.servera.run`). Kept for when the zone
  outgrows Cloudflare's record limits.
- **Proxying traffic through Cloudflare:** every installation's traffic under the project's account,
  its terms and its cost. Names only point.

## Consequences

- Cloudflare's free plan allows 200 records in this zone: about a hundred installations. The Pro plan
  (3,500) is the next step, then the delegated zone.
- `*.servera.run` itself leads to `127.0.0.1`, for a minute at a time (added 2026-12-22): a name that does
  not exist is remembered as missing for half an hour, by whoever tried it before it was claimed or
  published. An installation's own records take precedence.
- The edge image gains a DNS provider module (acme-dns), which also lets custom wildcard domains
  (ADR 0061) get one certificate instead of one per name.
- Moving an installation to its own domain (Settings) is required before this ships: a free name
  must never be a dead end.
- The project answers abuse reports for names it hands out.
