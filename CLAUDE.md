# Servera: working conventions

- Everything in the repository is written in **English**: code, comments, docs, commit
  messages, PR descriptions, ADRs.
- Every decision that is expensive to reverse gets an ADR in `docs/adr/` before or with the change.
- Docs are part of the work: a feature or ops step is not done until it is documented in `docs/`.
- Keep `docs/ROADMAP.md` status markers current.
- Never commit secrets (tokens, passwords, private keys, `.env` files).
- Commit messages: imperative mood, short subject line (≤ 72 chars), body explains why.
