# 0025. Moving from Railway: a kept move, a guided cutover, Move Back

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

The importer recreates a Railway project in one request ([import guide](../guides/import-from-railway.md))
and can copy its databases. What came after was left to the person: copy the data again right before
switching, change each domain's DNS, wait for certificates, and know how to go back. Doing it by hand
for a real project showed the gaps: nothing on screen said what was left, the last copy and the DNS
change had to be timed by hand, and anything written on Railway between the last copy and the switch
was silently lost. The Railway token was not kept, so every later step needed it again, and a copy's
success was only a line in a log.

## Decision

1. **The move is kept with the project.** Importing records a migration (`migrations` table): which
   Railway environment and service each Servera one came from, and per environment the latest copy
   of each database and its cutover. It lasts until the person finishes the move; a project
   imported before this has none.
2. **The Railway token is sealed with it, until the move is finished.** It is needed again for the
   cutover (to pause the Railway apps and open a temporary TCP proxy for the last copy) and for Move
   Back (to start them again). It is sealed like the Cloudflare token, never returned, and dropped
   when the move is finished or on request; a step that needs it afterwards asks for it.
3. **Every copy is verified.** After a copy the agent counts, on both sides, the rows of every table
   (Postgres, exactly; partitions counted once), the documents of every collection (MongoDB) and the
   keys (Redis), and the move keeps the counts. The panel says "12 tables, 3,401 rows, the same as on
   Railway", or which differ. Older agents answer without counts; the copy is then only "Copied".
4. **The cutover is one guided job per environment, on the server.** In order: pause the Railway
   apps (optional), copy every database once more, apply each domain's Cloudflare plan (as reviewed:
   the plans' hashes must match), wait for the certificates, turn Cloudflare's proxy back on where it
   was. It runs on the server, so closing the browser does not stop it, and every step is recorded
   for the panel and the audit log. One press starts the job of every environment that is still on
   Railway (since 2026-12-27): people think of a project as moved or not, and one that was moved with
   an environment left behind looked finished. The jobs stay separate, so one that fails puts back
   only its own environment, and the move is not offered as finished while one is left.
5. **Pausing is the default.** Stopping the Railway apps (`deploymentStop`, the deployments kept to
   `deploymentRedeploy` later) means nothing written on Railway after the last copy is lost, for a
   minute or two of downtime. It is a choice in the confirmation, and not preselected when some
   domains must be changed by hand, since the site would stay down until they are.
6. **All or nothing until the domains are live.** If any step fails before the certificates are in
   place (the pause, a copy, a DNS change, a certificate that does not come within 10 minutes), the
   job puts back what it did: the records Servera replaced, the Railway apps running. Failing to turn
   the proxy back on does not move back: the domains work.
7. **Move Back.** After a cutover, Move Back restores the replaced records and starts the Railway
   apps again. What was written on Servera since stays here; it is not copied back.
8. **No copying over a switch.** Once a cutover runs or has switched, copying from Railway is
   refused: it would replace what was written on Servera since with Railway's older data.
9. **Domains Servera cannot change** (no Cloudflare token, or one that cannot edit the zone) are
   left to the person: the cutover shows the record to create and the panel shows each domain until it
   is Live.
10. **A restart ends a running job** and says so; Move Back stays available for what was switched.

## Alternatives considered

- **Ask for the Railway token at each step:** nothing sensitive is kept, but the cutover is the one
  moment that should be a single confirmation. The token can be dropped at any time instead.
- **No pause, only a last copy:** no downtime, but writes during and after the copy are lost without
  a word. Kept as the other choice, named for what it does.
- **Switch DNS first, then copy:** the site would serve the old data and accept writes that the copy
  then overwrites.
- **Continuous replication until the switch:** the right tool for large, busy databases, and the
  next step for them; a dump is enough for the projects this is for, and works for every engine
  today.

## Consequences

- An instance holds a powerful third-party token while a move is open; finishing the move removes
  it, and the panel says when it is kept.
- The cutover can stop apps on Railway. It only stops deployments of the environment being switched,
  and only after the confirmation that names them.
- `scripts/migration-test.sh` runs the whole move against fakes of Railway and Cloudflare and a real
  Postgres over TLS.
