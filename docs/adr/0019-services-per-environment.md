# 0019. A service may exist in some environments only

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Until now every service existed in every environment of its project: creating a service made an
instance in each environment, and a new environment got an instance of each service. Railway works
differently: a service can be added to one environment only, and real projects use that. A project
with `production` and `development` often shares one app (on two branches) while each environment
has its own database, cache and helpers under different names (`Postgres` and `Postgres-rd8S`).
Importing such a project with "every service everywhere" would show every service in both
environments, half of them empty and undeployable, and invite deploying a development helper in
production by mistake.

## Decision

- A service exists in an environment when it has a **service instance** there (the row that holds
  its configuration for that environment). No schema change: absence is the missing row.
- The canvas, the project sidebar and the command palette show only the services present in the
  selected environment; connections are drawn between present services only.
- The Railway importer creates each service everywhere, configures it per environment from that
  environment's Railway configuration, and **removes** it, with its variables, volume, domains and
  TCP proxies, from the environments where Railway does not have it (`Store.RemoveInstance`, only
  for instances that were never deployed).
- Creating a service from the dashboard or the CLI still creates it in every environment, and a new
  environment cloned from another gets that environment's services. Adding a service to one
  environment only, or an existing service to another environment, is a later dashboard feature.

## Consequences

- Code that looks up a service's instance in an environment must treat "not found" as "not in this
  environment", not as an error. Deploys, variables and settings of an absent service answer 404.
- Variable references to a service missing from the environment resolve like references to an
  unknown variable (empty, with a warning in the deploy log).
- Undoing this means creating the missing instances; nothing else depends on their absence.
