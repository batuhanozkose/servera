# Your account: two-step sign-in, password, sessions

Settings → **Account** ([ADR 0034](../adr/0034-account-security.md)). The dashboard controls every
server, database and secret of the installation, so its sign-in is worth a second step.

## Two-step sign-in

After the password, a six-digit code from an authenticator app on your phone (1Password, Google
Authenticator, Authy, Bitwarden, Microsoft Authenticator…).

1. **Set Up** shows a QR code. Scan it with the app, or, under *Cannot scan?*, enter the key by hand
   (time-based, 6 digits, 30 seconds). The QR code is drawn on your server: the key never goes to a
   QR service.
2. Enter the code the app shows and **Turn On**.
3. **Save the ten recovery codes** (Copy or Download). Each signs you in once when the phone is not
   at hand; they are shown only now. Keep them in a password manager or on paper, not on the server.

Turning it on signs out every other browser. From then on, signing in asks for the code after the
password; six digits sign in without a click. **Use a recovery code** takes one of the ten instead.
A code works once, and wrong codes count toward the account's sign-in limit (20 failures in
15 minutes) like wrong passwords.

When three or fewer recovery codes are left, the Account pane says so: **New Recovery Codes** makes ten
new ones (the old ones stop working). **Turn Off** goes back to a password alone. Both ask for the
password and a current code or a recovery code, and are recorded in the audit log.

What it covers: signing in to the dashboard, and so `servera login`, which is approved in a signed-in
browser. **API tokens are not asked for a code**: a token is a secret you created while signed in,
limited to the projects and role you chose, and revocable under API Tokens. A token cannot change how
the account signs in.

The owner sees *Two-step sign-in* on the setup checklist until it is on.

## Password

At least 12 characters. **Change Password** asks for the current one and signs out every other
browser.

## Where you are signed in

Every browser signed in as you, with its address and when it was last active. **Sign Out** ends one,
**Sign Out Everywhere Else** all but this one. CLI sign-ins are API tokens, listed under API Tokens.

## Locked out

On the control plane's server (whoever can run commands there already has the server and its secret
key, so this opens nothing new):

```bash
# Lost the phone and the recovery codes: two-step sign-in off, signed out everywhere.
docker exec servera-server servera-server account reset-two-step you@example.com

# Forgot the password: a new random one is printed once; change it after signing in.
docker exec servera-server servera-server account reset-password you@example.com
```

Both are recorded in the audit log. There is no reset by email: an installation has no mail server it
can count on.

## Tests

```bash
scripts/two-step-test.sh   # setup, sign-in with codes and recovery codes, replay, tokens,
                           # password change, sessions, and both server commands
```
