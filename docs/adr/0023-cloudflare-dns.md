# 0023. Setting up custom domains through Cloudflare's API

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

A custom domain works once its DNS record points at Servera ([domains guide](../guides/domains.md)).
Servera shows the record to create, but creating it by hand at the DNS provider, for every domain of
every project, is the slowest and most error-prone part of moving a project: a typo, a forgotten
grey cloud, or the old record left in place. Most people we expect run their DNS on Cloudflare.

Railway solves this with **Domain Connect**: its template is registered with Cloudflare, and a
button sends the user to Cloudflare to approve the records. Cloudflare supports only the
synchronous, signed flow: every request is signed with the service provider's private key, whose
public key is published in DNS under the template's `syncPubKeyDomain`, and each template is
onboarded by Cloudflare by hand. A self-hosted, open-source product cannot use that: every
installation would need its own onboarded template, or all of them would share one private key,
which would then be public. Railway users also report the flow failing and records created proxied
(orange cloud), which breaks certificate issuance.

## Decision

1. **An API token the owner creates.** Settings → Cloudflare takes a Cloudflare API token with
   **Zone → Zone → Read** and **Zone → DNS → Edit**, limited to the zones the owner chooses. It is
   stored sealed (like SMTP credentials) and never returned. Saving it lists the zones it can edit,
   so a wrong token fails at once. Only instance owners can set, use or remove it.
2. **Plan, confirm, apply.** For a custom domain in a zone the token can edit, the domain's Set Up
   panel offers **Set Up with Cloudflare**. Servera first computes the change and shows it, record
   by record: what exists now (with its proxy state) and what it becomes. Nothing changes until the
   owner confirms. Then Servera applies it and checks the domain at once.
3. **The records.** The target is the one in the Set Up panel ([domains guide](../guides/domains.md)):
   a CNAME to the service's generated domain, also at the zone apex (Cloudflare flattens it), so the
   record stays right when the service moves between nodes; A/AAAA to the server's public addresses
   when the generated domain is not public. Existing A, AAAA and CNAME records of that name are
   replaced, since Cloudflare does not allow them next to a CNAME; every other type (TXT, MX, CAA…)
   is left alone. New records are **DNS only** with automatic TTL.
4. **The way back.** Servera keeps the records it replaced. **Move Back** restores them exactly
   (type, content, proxy state, TTL) and removes what Servera created. A move from Railway can be
   undone in seconds until the owner is sure.
5. **Proxy after the certificate.** Once a domain is Live, the panel offers to turn the Cloudflare
   proxy on for its records, reminding that the zone's SSL/TLS mode must be Full (strict). Servera
   does not change zone settings.
6. **One project at a time.** A project's domains that still point elsewhere can be set up from one
   list, one confirmation per domain.

## Alternatives considered

- **Domain Connect (as Railway):** impossible for self-hosted installations, as above.
- **Cloudflare OAuth:** not offered to third-party applications in general.
- **A global API key:** full access to the whole account; a scoped token limits the damage of a leak
  to DNS of the chosen zones.
- **Other DNS providers:** the same flow fits any provider with an API (Route 53, Hetzner DNS,
  DigitalOcean). Cloudflare first; the code keeps the provider behind an interface.

## Consequences

- Whoever holds an owner session can rewrite DNS in the zones the token covers. The token should
  cover only the zones Servera serves; the confirmation step and Move Back limit mistakes, the audit
  log records every change.
- Servera never edits records it was not asked to: only the names of domains set up through it.
- If someone edits the records in Cloudflare afterwards, Move Back refuses rather than overwrite
  their change, and says what differs.
