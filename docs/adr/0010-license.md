# 0010. License

- **Status:** Proposed (decision needed before the first public release)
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

## Proposal

**Apache-2.0**, because the goal is a widely used self-hosted tool, there is no hosted business to
protect, and permissive licensing removes friction for companies adopting it.
