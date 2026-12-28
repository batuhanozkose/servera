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
   does not change zone settings. *Since 2026-12-28:* where a record it replaces was behind the proxy, the
   proxy goes back on by itself. Left to the person, a site stayed without the protection it had, its
   server's address was public, and an app that accepts only Cloudflare's requests refused everybody. The
   domain check does it once the domain is Live, and looks for that every minute in the first hour. It
   leaves records alone that were edited in Cloudflare since, and a person's later choice stands. What Cloudflare
   refuses is shown with the domain and tried again. Right after it went on, by itself or by hand, Servera asks
   Cloudflare's nameservers for the address and requests the domain there: public DNS would show a broken site only
   minutes later. If for 15 seconds Cloudflare cannot reach the server (520 to 530), asks it without HTTPS (the
   mode Flexible, which sends visitors in circles) or has no certificate for the name (its free one covers one level
   below the zone), the proxy goes off again, and stays off until a person turns it on, here or in Cloudflare. Where
   nothing can be seen at once, the checks of the first hour decide the same, over public DNS. A plan leaves a record that
   Servera made as it is, however its proxy stands. A wildcard's proxy comes back as soon as its record
   leads here: its names get their certificates one by one, on their first visit, through the proxy. A change
   of one domain's records waits for another, so this cannot write over a Move Back.
6. **One project at a time.** A project's domains that still point elsewhere can be set up from one
   list, one confirmation per domain.

## Alternatives considered

- **One Domain Connect template for every installation (as Railway):** either its signing key is
  shared and therefore public, or the project runs a central signing service that every
  installation depends on and that learns every domain. Rejected; each installation can bring its
  own template instead (below).
- **Cloudflare OAuth:** not offered to third-party applications in general.
- **A global API key:** full access to the whole account; a scoped token limits the damage of a leak
  to DNS of the chosen zones.
- **Other DNS providers:** the same flow fits any provider with an API (Route 53, Hetzner DNS,
  DigitalOcean). Cloudflare first; the code keeps the provider behind an interface.

## Later: bring your own Domain Connect template

An owner who prefers it can register their own installation as a Domain Connect service provider,
once, and use that instead of a token. Nothing is shared between installations: the signing key is
generated by and stays on that installation.

- **Why it is worth offering:** Servera then holds no credential that can edit DNS; every change is
  approved by the owner on the DNS provider's own screen, so a compromised server cannot rewrite
  DNS. It may also work with other DNS providers that support Domain Connect.
- **What the owner does, by Cloudflare's rules:** add the template to the public
  [Domain-Connect/Templates](https://github.com/Domain-Connect/Templates) repository by pull
  request, then email Cloudflare (domain-connect@cloudflare.com) with the template, the domain of
  its public key and a logo, and wait for Cloudflare to onboard it. This takes days, and Cloudflare
  decides; the token path keeps working meanwhile.
- **What Servera does:** Settings → Domain Connect generates the signing key pair, shows (or, with
  Cloudflare, creates) the TXT record that publishes the public key, generates the template file
  (provider and service IDs from the owner's domain, records DNS only by default) and the email
  text, and checks when the template is live. Then Set Up with Cloudflare opens Cloudflare's own
  approval screen with a signed request instead of calling the API; Move Back stays as it is.
- **Choice per installation:** API token (fast), Domain Connect (no stored credential), or records
  by hand. Built after the first production migration, which the token path covers.

## Consequences

- Whoever holds an owner session can rewrite DNS in the zones the token covers. The token should
  cover only the zones Servera serves; the confirmation step and Move Back limit mistakes, the audit
  log records every change.
- Servera never edits records it was not asked to: only the names of domains set up through it.
- If someone edits the records in Cloudflare afterwards, Move Back refuses rather than overwrite
  their change, and says what differs.
