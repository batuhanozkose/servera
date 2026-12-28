# 0077. Phone notifications: grants, encryption and what a phone receives

- **Status:** Accepted (details ADR 0075's "Notifications through a relay the project runs"); extended by ADR 0082 (the Mac) and ADR 0139 (Android)
- **Date:** 2026-12-17

## Context

ADR 0075 decided that one App Store app serves every installation, and that notifications reach
it through a small relay the project runs, [servera-build/push](https://github.com/servera-build/push): the relay holds the app's APNs
key, never sees what a notification says, and an installation can notify only the phones paired
with it. It left open how the payload is encrypted, what the relay's API is, which events a phone
receives, and how an installation learns where the relay is. Those are hard to change once phones
in the field depend on them.

## Decision

### Encryption: HPKE to a key the phone made for this installation

- For each installation it pairs with, the app makes an **X25519 key pair** and keeps the private
  key in the Keychain, in an access group it shares with its notification service extension.
- The installation encrypts each notification with **HPKE** (RFC 9180, base mode):
  DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, ChaCha20-Poly1305, info `servera push v1`. A standard
  suite, in Go's standard library and in CryptoKit, so neither side carries its own cryptography.
- The ciphertext (encapsulated key, then sealed bytes) travels base64 in the APNs payload under
  `e`, next to `aps` with `mutable-content` and a placeholder alert ("New notification"). The
  extension decrypts it and shows the real title and text; if it cannot, the placeholder stays.
  Apple and the relay see only the placeholder, the installation's id (to pick the key) and the
  ciphertext.
- The plaintext is JSON: version, event type, severity, title, text, time, and the ids of the
  project, environment and service, so a tap opens the right screen.

### The relay's API

- `POST /v1/grants` from the app with its APNs token and environment (sandbox for development
  builds, production for TestFlight and the App Store) returns a **grant**: 32 random bytes,
  base64url. The relay keeps only the grant's SHA-256, so its database cannot be used to push.
- The grant is the bearer for everything else: `PUT /v1/grants` (a new APNs token),
  `DELETE /v1/grants` (the app unpaired, or the installation revoked the phone), and
  `POST /v1/push` from the installation with the ciphertext, a collapse id and an urgency.
- One grant per phone **and** installation: revoking one never silences another.
- The relay answers `410 Gone` when Apple says the token is no longer valid, and deletes the
  grant; the installation then forgets the phone's subscription.
- Rate limits per grant (a burst of 20, then one every 6 seconds; 2,000 a day) and per address for
  new grants. A grant unused for 90 days is removed.
- Storage is one SQLite file: the relay holds a token, a grant hash and counters per phone, and
  nothing worth a database server.

### The relay's address travels with the grant

The app is built with its relay's URL, and gives it to the installation with the grant and the
public key. An installation needs no setting, and a fork of the app with its own APNs key and
relay works with every installation unchanged. The installation only posts to an `https` relay
that passes the same outbound checks as webhooks (private addresses refused unless
`SERVERA_ALLOW_PRIVATE_DESTINATIONS` is set).

### What a phone receives

- Each phone has its **own subscription**, set from the phone: on or off, and which events. The
  default is every event marked critical or warning in the event catalog, plus a node going
  offline or running low on disk.
- A phone receives a project's events only while its person has a role in the project's
  workspace, and platform events (servers, the control plane's backups) only while they
  administer the installation. Checked at each send, so a removed member stops receiving at once.
- Revoking the phone (from the dashboard, or by a password reset or SCIM) deletes its
  subscription and tells the relay to delete the grant.

### Live Activities: a deploy the phone started

A phone that starts a deploy shows it as a Live Activity (Lock Screen, Dynamic Island) and posts
the activity's own push token to `POST /devices/current/activities` with the deployment's id. The
installation follows the deployment every few seconds and sends each new phase through the relay's
`POST /v1/activity`, with the grant of the phone's notifications (no notifications, no relay, no
Live Activity); once the deployment is live or failed it ends the activity, which stays on the Lock
Screen ten minutes after a success and thirty after a failure, and forgets it.

The system draws a Live Activity from its state without the app, so that state cannot be sealed.
It holds the phase and when it began, nothing else: the project's and service's names are in the
activity's attributes, which the phone set itself and never leave it. The relay and Apple learn
that some deploy on that phone moved from building to deploying.

## Alternatives considered

- **A custom scheme** (X25519, HKDF, AES-GCM, hand-assembled): the same strength, but two
  implementations to keep identical by hand. HPKE is the standard for exactly this.
- **One grant per phone** shared by all installations: an installation could then see that two
  installations reach the same phone, and revoking one would silence the others.
- **A relay setting on the installation**: every installation would have to be told about a
  fork's relay; the app knowing its own relay keeps the pair consistent.
- **Channels as today** (owner-set, installation-wide) with a "phone" kind: phones belong to
  people, and what one person wants on their lock screen is not the team's choice.

## Consequences

- A notification shows real text only after the extension runs; with no extension (or a key lost
  on a restored phone) it reads "New notification" until the app re-registers.
- The relay is the one part the project hosts. It needs an APNs key (`.p8`) from the Apple
  developer account that publishes the app, and an address the app is built with:
  `https://relay.servera.build`, a Servera service like any other.
- Live Activities go through the same grants with the activity's push token; they carry no
  secret, only a deploy's phase, and only for a deploy started on the phone. A deploy started
  elsewhere does not appear on its own; push-to-start would allow it, later.
