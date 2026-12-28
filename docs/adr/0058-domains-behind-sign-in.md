# 0058. Domains behind sign-in

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

Every domain was open to the internet. A pull request's preview, a staging site or an internal tool
could be found by anyone who guessed or saw its address, and an app had to bring its own login to
keep strangers out. Railway offers this only on its Enterprise plan.

## Decision

1. **A domain can be protected**: only people who can see its project in Servera (any role) get
   through, after signing in to Servera. A switch on the domain turns it on and off at once, without
   a deploy.
2. **The edge asks the control plane about every request** (forward auth): `GET /api/edge/check`
   with the request's host, path and method and the visitor's cookies. A 2xx lets the request on to
   the service; any other answer goes back to the visitor as it is. The control plane's own node asks
   its upstream directly; other nodes ask its public address.
3. **Sign-in crosses domains by a one-time grant.** The dashboard's cookie never reaches a protected
   host, and the host's never reaches the dashboard. A visitor without a valid cookie for the host is
   sent to `/api/edge/signin` on the dashboard; signed in (or after signing in) and able to see the
   project, they are sent back with a grant that works once and for a minute, which the check turns
   into the host's own cookie (`servera_access`, HttpOnly, Secure over HTTPS, seven days). Grants and
   cookies are sealed with the installation's key and bound to their host.
4. **Access is checked on every request**, with each yes reused for a minute: someone removed from
   the workspace is shut out within a minute, whatever their cookie says.
5. **The service never sees the access cookie** (since 2026-12-29 no service does, an open one neither): the edge removes it before the request reaches the
   service, so the service's logs cannot leak it.
6. **A request that is not a page** (not a GET or HEAD, or asking for JSON) gets 401 instead of a
   redirect to a sign-in page it cannot show.
7. **Fail closed.** An agent that does not know forward auth (`FeatureEdgeAuth`) gets no route for a
   protected domain, rather than one that serves it to anyone; nor does a route whose auth address
   cannot be used. A host the control plane does not know is never let through.

## Alternatives considered

- **HTTP basic auth with a shared password.** Simple, but a password passed around a team is not
  revoked when someone leaves, and it says nothing of who came in.
- **An identity-aware proxy as another service** (oauth2-proxy). Another moving part to deploy and
  configure for each domain; Servera already knows who can see a project.

## Consequences

- Each request to a protected domain costs a round trip to the control plane; on another node, one
  over the internet. Protection is meant for previews, staging and internal tools, not for a busy
  public site.
- If the control plane is down, protected domains answer with an error; open domains are unaffected.
- A visitor's identity is not passed to the service yet; a protected app that wants to know who is
  calling still needs its own sign-in.

## Amendment: the cookie ends with the session (2026-12-23)

The host's cookie stood on its own for seven days, and the check behind it asked for membership only,
which a deactivated account keeps (ADR 0073). Decided:

- **A grant and the cookie made from it carry the dashboard session they came from** (its hash, sealed
  with the rest) and end with it: when it is signed out, there or from another device (a changed
  password signs out the others), when it runs out, when the password is reset on the server, and when
  the account is deactivated. Seven days stays the most.
- **That is asked on every request, without the minute.** Only the yes about the project is reused. It
  is one more lookup by key beside the domain's.
- **A deactivated account has no role**, in the one place each kind of role is read (project,
  workspace, installation), so no check has to remember it. Its memberships stay, and others can still
  change or remove them.
- **What is already open in the dashboard ends too**: a shell, the logs and the live changes ask again
  every few seconds whether their person is signed in and has the role.
- **What is already open at a protected domain does not.** The edge asks before it passes a request on, not
  while an answer lasts: a WebSocket or a stream of events goes on until either side closes it. Ending
  those would take the edge knowing whose each one is, which Caddy does not.

Cookies of earlier releases do not name their session. They work while a session of the account from
before they were made still stands; without one, the visitor signs in again. They are gone within seven
days.
