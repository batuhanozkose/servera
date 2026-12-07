# 0006. Builds: BuildKit with Railpack (zero-config) or Dockerfile

- **Status:** Accepted
- **Date:** 2026-12-07

## Decision

- Builds run on the node in a dedicated **BuildKit** daemon (`servera-buildkit`).
- **Railpack** (MIT, Railway's builder) is embedded as a Go library: the agent generates the build
  plan and converts it to BuildKit LLB itself, so no frontend image is pulled at build time. This
  gives Railway-compatible zero-config builds for Node, Python, Go, PHP, Ruby, Java, Rust, Elixir,
  Deno, .NET, static sites and more.
- If the repository has a `Dockerfile` (or one is configured) and no builder is forced, it is used.
- Sources are fetched as a **shallow clone of the exact commit**; credentials go in a per-command HTTP
  header scoped to the repository owner and are never written to disk or logs (see
  [ADR 0016](0016-build-isolation.md) for build isolation). All variables are available to the build as BuildKit
  secrets (Railpack) or build args (Dockerfile).
- Images are loaded into the node's Docker. A registry for multi-node is added with M13.

## Consequences

- The Railpack version Servera embeds decides how apps are detected; upgrading it is a deliberate,
  tested change (pinned in `go.mod`).
- Build isolation from the host relies on BuildKit's sandbox; Railway's October 2026 incident started in
  build infrastructure, so rootless BuildKit is on the hardening list.
