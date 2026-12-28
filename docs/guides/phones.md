# iPhone and Mac apps

Your projects on your iPhone, iPad and Mac, and soon on Android: how they are doing, what they print, and what needs you. On
the Mac the app also [turns the Mac into a server](your-own-computer.md) and deploys
[a folder you drop on it](drop-a-folder.md). Its code is in
[servera-build/ios](https://github.com/servera-build/ios), and the Android app's in
[servera-build/android](https://github.com/servera-build/android).

## Install

- **iPhone and iPad** (iOS 18 or later): [Servera on the App Store](https://apps.apple.com/app/id6848118140).
- **Mac** (macOS 26 or later): download
  [Servera.dmg](https://github.com/servera-build/ios/releases/latest/download/Servera.dmg), open it
  and drag Servera to Applications. It is notarized by Apple, and updates itself: **Servera → Check
  for Updates…** checks at once.
- **Android** (Android 9 or later): on its way to Google Play.

## Connect an app

1. On the dashboard, open **Settings → You** and choose **Connect a Phone or Mac**.
2. On a phone, scan the code with the camera, or open the app and choose **Scan Code**. On a Mac,
   choose **Open on This Mac**, or **Copy Link** and paste it in the app on the Mac you want to pair.
   With the dashboard open on the phone itself, choose **Open on This iPhone** (or **Device**, on Android).
3. The app shows the installation's address. Connect only to an installation you signed in to and
   asked for a code.

The code works once and for two minutes. The dialog closes by itself when the app is paired.

Each app gets a device token of its own, with your access. It is not one of your
[API tokens](api-tokens.md): it stands with your browsers under **Where you are signed in**, with when
it was last used.

## Settings that ask who you are

Two-step sign-in, backups and their recovery key, sign-in providers, administrators and pairing another
app ask for your [passkey](account-security.md#passkeys), or for your password and a code when two-step sign-in is on.
The passkey is asked for in a sheet that shows a page of your own dashboard. The app may then change them for ten
minutes; another app, or a script's API token, may not ([ADR 0079](../adr/0079-paired-apps-confirm-the-password.md),
[ADR 0130](../adr/0130-a-passkey-confirms-risky-steps.md)). Changing the password and turning two-step
sign-in off always ask for the password. An account that signs in only through an identity provider
has nothing to confirm with, and makes these changes in the dashboard.

## Sign an app out

Choose **Sign Out** in the app's ⋯ menu under **Settings → You → Where you are signed in**, or
**Sign Out…** in the app's own account menu. Either signs the app out at once.

## Approve a CLI sign-in

`servera login` shows a code. In the app, open **Settings → You → Agents and Tokens**, choose
**Approve a Sign-In** and type it: the app shows the computer's name, its address and when it asked,
and approves with Face ID or the passcode. As in the dashboard, the code is typed, never followed
from a link, so a code someone sends you is a reason to stop. The token the CLI receives expires no
later than the phone's own.

## Notifications

In the app, open **Settings → Notifications** and turn on **Notifications on this iPhone** (or iPad,
or Mac). The system asks for permission the first time. The device then receives what you choose
under **What it gets**: by default every event that is critical or a warning (a crash, a failed
deploy or backup, a takeover, an alert of a service), and, if you administer the installation, a
server going offline, a disk filling up or failing. **Send a Test**, in the same dialog, checks the
whole way.

A question that [waits for your yes](ask-first.md) always comes, whatever you chose: one notification at a
time, however many an agent asks. An app that cannot answer yet says to answer in the dashboard.

Each phone sets its own notifications, for each installation it is paired with. A phone receives a
project's events only while you are a member of its workspace; removing you, or signing the phone
out, stops them at once. The phone's ⋯ menu under **Where you are signed in** says whether it gets
them.

### How they travel

Apple and Google deliver notifications only for the app's publisher, so they go through a small relay the
project runs at `relay.servera.build` ([servera-build/push](https://github.com/servera-build/push)). The relay never sees
what a notification says:

- When you turn notifications on, the phone makes a key for this installation and gives it the
  public half; the private half never leaves the phone.
- The installation seals each notification to that key. The relay and Apple or Google carry only the
  sealed bytes. With Apple a placeholder goes along, "New notification", which the app replaces with the real
  text on the phone; on Android the app shows the notification itself.
- The relay holds, per phone and installation, Apple's token for the phone (on Android, the id Google
  gives the app) and a grant that lets
  the installation reach it. Signing the phone out drops the grant.

The installation sends to the relay over HTTPS, so it needs to reach `relay.servera.build` on
port 443. If it cannot,
or the relay is down, everything else works and notifications do not arrive; the dashboard's other
[channels](alerts.md) (email, Slack, Telegram, webhooks) are unaffected. The design is
[ADR 0077](../adr/0077-phone-notifications.md), and for Android
[ADR 0139](../adr/0139-android-notifications-through-firebase.md). An Android phone without Google Play services gets no
notifications.

## Reaching the installation

The phone talks to the installation's own address, as the dashboard does, so it needs to reach it:
over the internet, or on a VPN such as Tailscale for a private installation. Nothing about your
projects goes through any other server; notifications go through the relay sealed, as above.
