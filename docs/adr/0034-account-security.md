# 0034. Two-step sign-in, passwords, sessions and recovery

- **Status:** Accepted
- **Date:** 2026-12-10

## Context

The dashboard controls every server, database and secret of an installation, and is usually on a
public address. Until now an account had a password and nothing else: no second step, no way to
change the password, no list of where it is signed in, and no way back in after a lost password
other than editing the database. A Servera installation has no mail server of its own, so a reset
link by email is not something it can count on.

## Decision

1. **Two-step sign-in with an authenticator app (TOTP, RFC 6238).** SHA-1, 6 digits, 30-second
   steps, one step of clock drift either way: what every authenticator app reads. The secret
   (20 random bytes) is stored encrypted with the installation's secret key, like other secrets.
   A code is accepted once: the last step used is kept, so a code seen over a shoulder cannot be
   replayed within its minute.
2. **Turning it on proves the app works.** Setup returns the secret, an `otpauth://` URI and its QR
   code (rendered on the server as SVG, so the secret never reaches a third-party service); it is
   kept as pending until a code from the app confirms it. Turning it off, and new recovery codes,
   need the password and a current code.
3. **Ten recovery codes**, shown once when two-step sign-in is turned on, each usable once. They are
   random (50 bits each) and stored as SHA-256 hashes; a code is long enough that a slow hash adds
   nothing.
4. **Sign-in is two requests.** A correct password for an account with two-step sign-in returns a
   challenge instead of a session: an opaque token kept in memory for five minutes, bound to the
   account, good for five attempts. The second request sends the challenge and a code (or a recovery
   code) and gets the session. Wrong codes count toward the account's sign-in limit like wrong
   passwords. A restarted control plane forgets challenges; signing in again is the cost.
5. **What a second step covers.** Dashboard sessions, and so the CLI's browser sign-in (approved from
   a session). API tokens are not asked for a code: a token is already a secret the person created
   while signed in, scoped and revocable.
6. **Password changes and sessions.** Changing the password needs the current one and signs out every
   other session. The account lists its sessions (browser, address, last seen) and can sign out one
   or all others. Turning two-step sign-in on or off signs out the other sessions too.
7. **Recovery is on the server.** `servera-server account reset-password <email>` sets a new random
   password and prints it; `servera-server account reset-two-step <email>` turns two-step sign-in
   off. Both run where the control plane runs (`docker exec servera-server …`), sign the account out
   everywhere, and are audited. Whoever can run them already has the server and its secret key, so
   they open nothing new. No email reset: an installation has no mail server it can rely on.
8. **Nudged, not forced.** The setup checklist asks the owner to turn it on; it is not required, so an
   installation on a private network is not made harder to enter.

## Alternatives considered

- **WebAuthn passkeys first:** stronger against phishing, but tied to the panel's exact domain (which
  changes when an installation moves from an address to a domain) and heavier to recover. A later
  addition beside TOTP, not instead of it.
- **Codes by email or SMS:** needs a provider the installation does not have, and SMS is the weakest
  second factor.
- **A session before the second step, marked partial:** every route would have to check the mark;
  a challenge that is not a session cannot be misused by a route that forgets.

## Consequences

- `users` gains the encrypted secret, a pending secret, the last step used and the time it was turned
  on; recovery codes have their own table.
- `scripts/two-step-test.sh` covers setup, sign-in, replay, recovery codes, password change and the
  server's recovery commands end to end.
