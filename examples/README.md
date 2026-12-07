# Examples

Minimal apps that Servera builds and runs without any configuration (Railpack), one per language,
plus one with a Dockerfile. Each answers `Hello from <language>` on `$PORT`.
`scripts/languages-test.sh` deploys all of them and checks the answers; the
[languages guide](../docs/guides/languages.md) explains what each needs.

```bash
cd examples/go && servera up --new
```
