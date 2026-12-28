# 0139. Android notifications through Firebase

- **Status:** Accepted (extends ADR 0077)
- **Date:** 2026-12-28

## Context

The Android app has every page the iPhone app has, but an installation cannot notify it: the relay spoke to
Apple's push service only. An Android app that is closed can be woken by one service on nearly every phone,
Google's Firebase Cloud Messaging (FCM). Google Play also needs the app to say what it does with the phone's data.

Google is replacing what FCM addresses a phone by. Registration tokens are deprecated, and the Firebase
installation id (FID) takes their place, with calls of its own in the app and a field of its own in the API.

## Decision

An Android phone gets its notifications as an iPhone does (ADR 0077), with these differences.

- **The relay sends to Firebase too.** A grant may be for `android` and then holds the phone's FID in place of
  Apple's token. Google's service account key stays with the relay, as Apple's key does, and it may do nothing but
  send. A relay may have either key or both, and refuses a grant it could never send for.
- **FIDs from the first version,** not registration tokens: no phone has to be moved later.
- **Data messages only.** Google passes on the ciphertext and the installation's id. Android shows nothing by itself;
  the app opens the message and shows it. So there is no placeholder on its way, as Apple needs one.
- **Google is asked for nothing before the person turns notifications on,** and forgets the phone when the last
  installation's are turned off. Firebase's own start is off, there is no Analytics, and the part that reports use
  is taken out of the app. A test holds this.
- **Only what Google says of the phone itself ends a grant** (`UNREGISTERED`, or an id it does not accept). A wrong
  project or a refused message is an error to try again, not a reason to forget every phone.

The installation needs no change, and does not know what kind of phone it notifies.

## Alternatives considered

- **UnifiedPush**, without Google: it needs a second app on the phone that the person picks and keeps running. It may
  come beside Firebase, for phones without Google's services: the app and the relay both have one place for it.
- **A connection of the app's own** to the installation: Android stops it, or shows a notification for as long as it
  is open, and it costs battery for each installation.
- **Letting Google show a placeholder** (`notification` messages): they come even when the app may not run, but say
  "New notification" and nothing else.

## Consequences

- Phones without Google Play services get no notifications from an installation.
- Some makers stop apps in the background, and then a message waits until the app is opened. A placeholder from Google
  would arrive on some of those phones.
- The project keeps a Firebase project and its service account key, besides Apple's.
- Live Activities have no counterpart in the relay: the Android app asks the installation how a deploy it started
  goes on.
