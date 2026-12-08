# Domains

Every web service gets a **generated** domain, `<service>-<project>.<base domain>`, which works as
soon as the service is deployed. A **custom** domain (`api.example.com`) works once its DNS points at
Servera; until then Servera says so, shows what the domain points at now, and gives the record to
create.

## What the states mean

Servera looks up every custom domain through public resolvers (1.1.1.1 and 8.8.8.8 by default),
right after it is added, then every 10 minutes until it is live, and every 6 hours after that.
**Check Again** in the domain's **Set Up** panel looks right away.

| State | Meaning | What to do |
|---|---|---|
| **Live** | DNS points here and the domain serves HTTPS with a valid certificate. The row shows when the certificate runs out; it renews by itself. | Nothing. |
| **Waiting for certificate** | DNS points here; the certificate is requested on the first HTTPS visit. | Open the domain once. |
| **Points to Railway** (or another host) | DNS still points at another platform, which keeps serving it. Normal right after an import. | Switch the record when you are ready (below). |
| **Points elsewhere** | DNS points at an address that is not this installation. | Check the record. |
| **Behind Cloudflare proxy** | The record is proxied (orange cloud): Servera sees Cloudflare's addresses and cannot tell where the requests go, and Cloudflare's HTTPS settings can block the first certificate. | Set the record to DNS only until the domain is live. |
| **No DNS record** | The name does not resolve. | Create the record. |
| **Check failed** | The resolvers did not answer. | Check Again later. |
| **Local** | A `*.localhost` address on a local installation. Needs no DNS. | Nothing. |

The state is information only: routing never depends on it. The edge serves a domain as soon as it
is added, so moving the DNS record is the only switch.

## The record to create

- **A subdomain** (`api.example.com`): a `CNAME` to the service's generated domain. If the service
  moves between servers the record stays right.
- **An apex domain** (`example.com`): `A` (and `AAAA`) records to the server's public addresses,
  because most DNS providers do not allow a CNAME at the apex. Providers with CNAME flattening
  (Cloudflare) also accept the CNAME.

The Set Up panel lists the exact records. On a local installation the generated domain is a
`*.localhost` name the internet cannot resolve, so the panel asks for an `A` record to the server's
public IP instead.

Servera knows its public addresses from each server's public endpoint and from
`SERVERA_PUBLIC_IPS` (comma-separated; for a load balancer or floating IP in front of the servers).
`SERVERA_DNS_RESOLVERS` (default `1.1.1.1:53,8.8.8.8:53`) sets the resolvers used for the checks.

## Moving a domain from Railway

After [importing from Railway](import-from-railway.md) the custom domains are already on the Servera
services, showing **Points to Railway**: Railway keeps serving them until the record moves. For each
domain, one at a time:

1. **Lower the TTL** of the record (to 60 or 300 seconds) a day ahead, so a move back is quick.
2. **Start with a domain nobody depends on** (a staging or admin subdomain).
3. **Change the record** to the one in the Set Up panel. On Cloudflare, set it to **DNS only** (grey
   cloud), so the first certificate request reaches the server directly and Servera can see the record.
4. **Wait for Live.** Check Again, then open the domain once if it says Waiting for certificate.
5. **Turn the Cloudflare proxy back on** if you want it, with SSL/TLS mode **Full (strict)**: the
   server has a valid certificate, so Cloudflare can verify it. Renewals use the HTTP challenge,
   which Cloudflare passes through to the server.
6. **Keep the Railway service** until the domain has been live for a while. Moving back is changing
   the record back.

Remove the domain on Railway only at the end: Railway stops serving it as soon as it is removed
there.

## Why a domain can only be tested for real on a public server

A certificate authority checks that the domain reaches the server that asks for the certificate.
A local installation is not reachable from the internet, so custom domains on it show where their DNS
points but never become Live. Test the switch on a public server with a domain you can afford to
break for a few minutes.
