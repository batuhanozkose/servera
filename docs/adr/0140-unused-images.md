# 0140. Unused images go by themselves

- **Status:** Accepted (extends ADR 0031)
- **Date:** 2026-12-28

## Context

ADR 0031 has every server remove the images Servera built and no longer needs. Everything else in Docker stayed, and
it piles up too: each update of Servera leaves the version before it (about 300 MB), and each image a service once ran
from a registry stays for good. On a server that had taken every release for two weeks, 28 of 48 GB of images belonged
to nothing. The dashboard showed "Images 48 GB" with **Free Up Space** beside it, which could free almost none of it.

Docker cannot say which of these may go. Its own `docker image prune -a` removes everything without a container: also
what a person built on the server, what a scheduled service runs tomorrow, and the version of Servera an update would
go back to.

## Decision

The six-hourly cleaning, and Free Up Space, also remove two more kinds.

**Images Servera fetched from a registry.** An image goes when all of this holds:

- Its digest is one a deployment ran on that very server. What a person pulled or built is not known, and stays.
- No container has it, running or stopped, and no deployment that runs or is on its way.
- It is of none of the last three deployments of a service that went live, nor of a deleted service that can still
  be put back.
- Nothing has used it for three days. Free Up Space does not wait.
- **Its registry gives it now.** The server asks, with the account of a workspace that ran the image on that very
  server. An image that was made there, came from a file, or is gone from its registry stays, and so does everything on
  a server without internet. Docker cannot be asked instead: it gives a digest to images that no registry has.

So what goes can be fetched again. Going back to an older deployment takes a download more.

**Servera's own images.** Of each, a server keeps the version it runs, the one before it for an update that has to be
taken back, and whatever is newer, which was fetched to be installed. Its registry is asked here too, so a server that got its
versions from a file keeps them. Where Servera was built from source nothing of this goes: there the images are
somebody's work. A server that was moved from there to a release loses the old builds of the agent and the control
plane, and keeps those a database or a function of a service still names.

A server takes back nothing it was just asked for: what something wanted in the last two hours stays, and who asks for
an image while it is being removed waits and then fetches it. A registry's account goes to a server only for an image
of that name which that server ran for the account's workspace.

**The button says what it does.** A server says how much would come free (a dry run, every five minutes while somebody
looks). It leaves out what a run would not get to: images of a registry that did not answer within the last hour, and those beyond
one run's questions. The button carries that figure, and is not there below 50 MB.

## Alternatives considered

- **`docker image prune -a`:** see above.
- **Removing what is known by its name:** a tag such as `postgres:18` may be somebody's own pull. A digest says exactly
  which image it is.
- **Cleaning only when the disk fills up:** by then a build or a database may have failed, and the figure on the page
  would still raise the same question.
- **A setting for how much to keep:** nobody who has a full disk knows what to put there.

## Consequences

- "The one before" goes by the date an image was built. After an update that failed and was taken back, the next one
  that works leaves the failed version there and removes the one that ran before. Going back to that by hand takes a
  download; the update itself takes back within minutes, before any cleaning.
- One run asks Docker Hub about 30 images at most, since it counts a question as a pull, and stops asking after four
  minutes. The rest follows in the next one.
- An image a person pulled goes too if a service ran the very same one on that server and no longer needs it. Docker
  does not say who asked for it, and it can be fetched again.
- Images from before deployments recorded digests (v0.1.0-rc.3 and earlier) are not known, and stay.
- Third-party images of the stack itself (Garage, BuildKit, the database's) stay when an update replaces them. There are
  few of them.
- An agent of an earlier version removes built images only, and its server's button has no figure.
