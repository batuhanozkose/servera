# railway-audit

A small, dependency-free Python script that explains where a Railway bill goes.
It was written to analyse the Railway bill that started Servera, and it will later become part of the Railway importer.

## Requirements

- Python 3.9+ (standard library only)
- A Railway account token, either:
  - `RAILWAY_API_TOKEN` in the environment ([create one here](https://railway.com/account/tokens)), or
  - a logged-in Railway CLI (`railway login`), whose token is read from `~/.railway/config.json`.

The token is sent only to `backboard.railway.com` and is never printed.

## Usage

Month-by-month invoice breakdown (exact prices from the invoices):

```bash
python3 tools/railway-audit/audit.py invoices
```

Per-project and per-service usage for one billing period:

```bash
python3 tools/railway-audit/audit.py usage --start 2026-11-05T00:00:00Z --end 2026-12-05T00:00:00Z
```

Add `--json` to `usage` to get the raw rows.

## Limitations

- Railway's usage API does not return usage for deleted projects/services or for
  projects that are pending deletion. Per-service totals can therefore be lower
  than the invoice. The `invoices` view is the source of truth.
- Usage history seems to be retained for roughly three months.
- Invoice line items are mapped to resources by Stripe product id. If Railway
  introduces new products they show up as `other`.
