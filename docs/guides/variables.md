# Variables and references

A service's variables are encrypted at rest and set in its containers at deploy. Edit them in the
service's **Variables** tab (one at a time, or all at once with **Edit as Text** in `.env` form);
**shared variables**, which every service of an environment receives, are in the project's
Settings. A service variable with the same name as a shared one wins. Changes apply on the next
deploy.

## References

A value can include other variables, as on Railway:

| Write | For |
| --- | --- |
| `${{NAME}}` | the service's own variable, or one Servera provides it |
| `${{shared.NAME}}` | a shared variable |
| `${{Postgres.DATABASE_URL}}` | another service's variable, by its name (or its slug) |

References are resolved at deploy, recursively; a reference to something that does not exist, or a
circle of references, becomes empty and is listed as a warning above the variables.

**An app waits for the databases it references.** When a database an app's variables reference is
itself being deployed (a template or an import starts both at once), the app's deployment waits
for it to go live before it starts, and before its pre-deploy command runs: its log says
"Waiting for Postgres to go live". A database that is live, failed or stopped is not waited for,
and none longer than ten minutes.

**Type `$` in a value** to pick a reference instead of remembering it: the list holds every variable
the value can use, the service's own first, then the shared ones and every other service's, with
the ones Servera provides. Keep typing to narrow it (`pgs` finds Postgres, `dburl` finds
`DATABASE_URL`), move with the arrow keys, and insert with Enter or Tab; Escape closes the list.
The `{}` button in the field does the same. References are highlighted where they are written, and
one that points at nothing in the environment is marked in amber.

## What Servera provides

Every service also receives, without defining them: `SERVERA_SERVICE_ID` and `_NAME`,
`SERVERA_PROJECT_ID` and `_NAME`, `SERVERA_ENVIRONMENT_ID` and `_NAME`, `SERVERA_PRIVATE_DOMAIN`
(its name on the private network), `SERVERA_PUBLIC_DOMAIN` once it has a domain, the TCP proxy's
address once it has one, a bucket's credentials, and Railway's names for all of these, so apps
imported from Railway keep working. They are listed under the variables as **provided by Servera**,
and can be referenced like any other (`${{api.SERVERA_PRIVATE_DOMAIN}}`).
