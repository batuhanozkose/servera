# 0061. Wildcard domains

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

Every domain was one name. A product that gives each customer an address (`acme.example.com`,
`globex.example.com`) needed a domain added for each, by hand or through the API. Railway takes
`*.example.com`.

## Decision

1. **A custom domain may be a wildcard**, `*.example.com`: every name of exactly one more label is
   served by its service (`acme.example.com`, not `a.b.example.com` nor `example.com`), as Caddy's
   host matcher does. A name with a domain of its own wins over the wildcard. A wildcard needs a
   domain of at least two labels (`*.com` is refused) and is never generated.
2. **Each name gets its own certificate, on its first HTTPS visit**, by HTTP-01 like any domain:
   the agent's on-demand ask approves names under a wildcard route. A wildcard certificate would need
   the DNS-01 challenge, and so a DNS provider module the stock Caddy image does not have.
3. **The DNS check looks through a name under it** (`servera-check.example.com`), which only the
   wildcard record answers, and reports it live once it points here, without probing HTTPS: a probe
   would spend a certificate on a name nobody uses. The record to create is `*`.
4. Behind sign-in (ADR 0058), the wildcard's setting covers every name under it.
5. **A name under another workspace's wildcard is the administrator's to add** (2026-12-29). It would win over
   the wildcard and get that service's visitors, with the cookies they have for it. Within the workspace that
   has the wildcard, any member adds one.

## Consequences

- Let's Encrypt issues at most 50 certificates a week per registered domain: a product with more new
  customer names a week than that needs DNS-01 and a wildcard certificate, which waits for an edge
  image with a DNS provider module.
- The dashboard does not link to a wildcard as an address to open.
