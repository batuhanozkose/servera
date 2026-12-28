# Variables

A service's variables are encrypted at rest and set in its containers at deploy. They are listed
under **Variables** on the service's page; **shared variables**, which every service of an environment
receives, are under **Variables** in the project's Settings and work the same way. A service variable
with the same name as a shared one wins. Changes apply on the next deploy:
[review and deploy them](changes.md) together, with a note.

### Shared variables and databases

Shared variables are for apps. A database does not receive one whose name makes a program run other code:
`PATH`, `HOME`, `LD_PRELOAD`, `NODE_OPTIONS`, `PYTHONPATH`, `BASH_ENV` and the like, and names that end in `_ARGS`
or `_EXTRA_FLAGS`. Set it on the database itself when it needs one, which takes a project admin; an agent [asks first](ask-first.md).

## Edit them

Values are hidden. Press one to see it and to change it where it stands: Enter, or leaving the
field, saves it, Shift+Enter starts a new line, and Escape keeps the value it had.

- **Add Variable**, at the end of the list, opens a new row: the name, Tab, the value, Enter, and it
  is ready for the next one.
- **Paste a `.env` file** anywhere on the page to add all of it. A name that is in the list already
  gets the new value. The message says how many were added and updated, which lines could not be
  read, and has **Put Back**.
- **A row's menu** (⋯) copies the value, renames the variable, seals it and deletes it. References to
  it in the same list follow a new name; one in another service has to be changed there, and that
  service's list says so.
- **The menu at the end of Add Variable** has **Edit as Text…**, the whole list as a `.env` file where
  a line you take out deletes its variable; **Copy All**, with every reference followed; and **Show
  Values**.
- A list of more than twelve has a search field, for a variable's name or what it references (`/`
  goes to it).

What waits for a deploy is marked in blue: **Added**, **Edited** or **Deleted**. **Put Back** gives a
variable the value it has in the running deployment. A shared variable can be put back only until you
leave the page.

## Sealed variables

**Seal** a variable (its menu → **Seal…**) when its value should reach the app and nobody else: a
payment provider's live key, a signing secret ([ADR 0051](../adr/0051-sealed-variables.md)).

- Deployments, cron runs and pre-deploy commands get the value as before.
- Nobody reads it again: the dashboard shows **Sealed**, and the CLI, the MCP tools and the API
  return its name without the value. A variable that references a sealed one still shows what it
  references, but not the value it gets.
- Copies of the environment, and so pull request previews, leave it out; give a preview its own
  test value. A database restored to a point in time keeps its sealed credentials sealed.
- **Replace Value** sets a new value, which stays sealed. Sealing cannot be undone: delete the
  variable and add it again to start over.
- One that is deployed can be put back after you replace or delete it, until the next deploy. Any
  other is gone, so deleting it asks first.
- **Edit as Text…** names sealed variables in a comment and never deletes them; a line with a sealed
  name replaces its value. **Copy All** leaves them out.
- `servera config pull` leaves sealed variables out of the file, and `apply` does not change them.

From the CLI: `servera variable set STRIPE_KEY --stdin --seal` (the value from standard input, so it
is not in your shell's history). Through the API, `seal` in the variables patch.

A sealed value is still in the container's environment: anyone who can open the service's terminal
can print it.

## References

A value can include other variables, as on Railway:

| Write | For |
| --- | --- |
| `${{NAME}}` | the service's own variable, or one Servera provides it |
| `${{shared.NAME}}` | a shared variable |
| `${{Postgres.DATABASE_URL}}` | another service's variable, by its name (or its slug) |

References are resolved at deploy, recursively. In the list a reference shows whose variable it is and
its name; rest on it to see what it leads to, with a password hidden. One to something that does not
exist, or a circle of references, becomes empty: the variable says so in amber, with the reference it
most likely meant, or **Choose Another**.

**A service can be renamed freely.** The references to it follow: they are written anew with its new
name in every environment, sealed variables included. Nothing has to be deployed for it, and a
service's private address stays as it was. Only a reference that is written outside Servera, in a
repository or a script, still has the old name.

**An app waits for the services it references.** When a database an app's variables reference is
itself being deployed (a template or an import starts both at once, or the database is redeployed),
the app's deployment waits for it to go live before it starts, and before its pre-deploy command
runs: its log says "Waiting for Postgres to go live". Apps deployed together as one
[change set](changes.md) wait the same way for each other: with `API_URL=http://${{api.SERVERA_PRIVATE_DOMAIN}}`
in web, Deploy starts api first and web once api is live. Apps that reference each other, directly
or through others, do not wait for one another. A service that is live, failed or stopped is not
waited for, and none longer than ten minutes.

**Type `$` in a value** to pick a reference instead of remembering it: the list holds every variable
the value can use, what suits the variable's name first (another `DATABASE_URL` for `DATABASE_URL`),
then the databases' addresses, the services' private names and the shared variables, and then the
rest. Keep typing to narrow it (`pgs` finds Postgres, `dburl` finds `DATABASE_URL`), move with the
arrow keys, and insert with Enter or Tab; Escape closes the list. On a touch screen a button at the end
of the field opens the same list.

## What Servera provides

Every service also receives, without defining them: `SERVERA_SERVICE_ID` and `_NAME`,
`SERVERA_PROJECT_ID` and `_NAME`, `SERVERA_ENVIRONMENT_ID` and `_NAME`, `SERVERA_PRIVATE_DOMAIN`
(its name on the private network), `SERVERA_PUBLIC_DOMAIN` and `SERVERA_PUBLIC_URL` once it has a domain, the TCP proxy's
address once it has one, and a bucket's credentials. A project imported from Railway also gets
Railway's names for these (`RAILWAY_*`), so its apps keep working
([ADR 0068](../adr/0068-railway-names-for-imports-only.md)). They can be referenced like any other
(`${{api.SERVERA_PRIVATE_DOMAIN}}`). The last row of the list, such as **2 shared, 10 from Servera**, opens
when you press it and shows them, with the shared variables the service receives before them.

## Variables of extensions

An [extension](extensions.md) that may do so adds variables of its own to the apps of its projects, for example the address
that errors are sent to. The service gets them with its next deployment. They are not a change that waits
for one, so nothing asks you to deploy.

- A name that the service or a shared variable has is never replaced. Set one of the same name yourself
  and yours counts, from the next deployment on.
- Databases and buckets never get any, and neither do pull-request previews when they copy an environment.
- You see their names and which extension they are from, not their values. No reference reaches them, and a
  `${{…}}` in one is plain text.
- They go with the extension: each service is without them after its next deployment.

In the API they are `extensions` in `GET /services/{id}/variables`; `live` says whether the running
deployment has the value.
