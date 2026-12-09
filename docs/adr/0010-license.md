# 0010. License

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Servera is self-hosted only; there is no hosted Servera Cloud. All dependencies chosen so far are
permissive (MIT, Apache-2.0, BSD) or MPL-2.0, so either candidate license works. GPL/AGPL tools are
used only as separate programs.

## Options

- **Apache-2.0:** maximum adoption and contributions, explicit patent grant; anyone may offer Servera
  as a hosted service.
- **AGPL-3.0:** anyone who offers a modified Servera over a network must publish their changes; some
  companies avoid AGPL dependencies.

## Decision

**Apache-2.0**, because the goal is a widely used self-hosted tool, there is no hosted business to
protect, and permissive licensing removes friction for companies adopting it.

## Consequences

- `LICENSE` holds the Apache License 2.0 text and `NOTICE` the copyright line; both ship in the CLI
  archives of every release.
- Contributions are accepted under the same license (Apache-2.0 section 5), with no separate
  contributor agreement.
- Dependencies stay permissive or MPL-2.0; GPL and AGPL tools run only as separate programs.
