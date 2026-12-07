# Builds

Servera builds every Git or uploaded (`servera up`) source on the node that runs it, with BuildKit
([ADR 0006](../adr/0006-builds.md)):

- **Railpack** (zero-config) when there is no Dockerfile: it detects Node, Python, Go, PHP, Ruby,
  Java, Rust, Elixir, Deno, .NET, static sites and more, like Railway.
- **Dockerfile** when the source has one at the configured path (default `Dockerfile`), or when the
  builder is set to `dockerfile`.

Build settings come from the service (set in the dashboard, or with `servera.ts` and
`servera config apply`), and `railway.json` / `railway.toml` in the source override them
([config as code](config-as-code.md)). All variables are available to the build:
as BuildKit secrets with Railpack, as build arguments with a Dockerfile.

Per-language notes (versions, start commands, frameworks) are in the [languages guide](languages.md).

## Dockerfile notes

- **Cache mounts are per service.** `RUN --mount=type=cache,target=/root/.npm` works as usual, and
  the cache is kept between builds of the same service. Servera prefixes the cache id with the
  service, so two services never share or overwrite each other's caches; you do not need to set
  `id=` yourself (an `id=` you set is kept, under the same prefix).
- **`# syntax=` lines are ignored.** Builds use the Dockerfile frontend bundled with BuildKit, which
  supports current Dockerfile syntax (heredocs, `RUN --mount`, `COPY --link`, and so on). Experimental
  `1-labs` features are not available.
- **Build steps reach the internet, not Servera.** `RUN` steps can download packages but cannot reach
  your databases or other services by their internal names: build-time migrations belong in a
  pre-deploy command, which runs inside the environment.

## Symlinks

Symlinks in the source that point outside it (for example to `/etc/...` on the build node) are
removed before the build, and each one is named in the build log. Symlinks inside the source, and
absolute links to paths that exist only in the image (such as `/app/node_modules/.bin/...`), are
kept.

## Root directory

For monorepos, set the service's root directory: the build context is that directory. It must be
inside the repository; a root directory that is a symlink out of the repository fails the build.
