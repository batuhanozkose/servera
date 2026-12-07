# 0003. Language and stack

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Servera has three runtime parts: a control plane (API, state, scheduling), a node agent
(containers, volumes, builds, edge configuration) and a dashboard. The agent runs on every
server, so it must be small, fast to start and easy to ship. The ecosystem we build on
(Docker/Moby, BuildKit, Railpack, containerd, Caddy, WireGuard tooling) is written in Go.

## Decision

- **Go** for the control plane, the node agent and the CLI. One module, several binaries
  (`cmd/servera-server`, `cmd/servera-agent`, later `cmd/servera`).
- **PostgreSQL** as the control-plane database, accessed with `pgx`; schema migrations are
  plain SQL files embedded in the binary and applied with `goose`.
- **HTTP + JSON** public API under `/api/v1`, described by an OpenAPI document. The
  dashboard, CLI and MCP server all use this same API.
- Agent ↔ control plane: the **agent dials out** and keeps one long-lived, authenticated
  WebSocket connection over TLS; the control plane pushes desired state and commands, the agent
  streams status, events, logs and metrics. No inbound port is needed on worker nodes.
- **TypeScript + React** for the dashboard, built with **Vite**, styled with **Tailwind CSS**,
  with **React Flow (xyflow)** for the project canvas. The built dashboard is embedded in the
  server binary and served from the same origin as the API.

## Alternatives considered

- **TypeScript/Node for the backend.** Faster UI/backend code sharing, but weaker fit for the
  container ecosystem, larger runtime footprint on every node.
- **Rust.** Excellent for the agent, but the libraries we depend on (BuildKit, Railpack,
  Docker client, Caddy) are Go-native; we would spend effort on bindings instead of product.
- **gRPC between agent and control plane.** Solid, but needs HTTP/2 end to end and more
  tooling; a WebSocket stream with typed JSON messages is simpler to proxy, debug and version.
  Can be revisited behind the same interface.
- **Next.js for the dashboard.** Server rendering adds a Node runtime to every installation for
  no real benefit in an authenticated single-page app.

## Consequences

- Servera ships as two static binaries plus container images; no Node.js at runtime.
- Contributors need Go and Node.js only for development.
- Message types between agent and server are versioned; the server must accept agents one
  minor version behind during upgrades.
