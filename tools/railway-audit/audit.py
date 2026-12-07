#!/usr/bin/env python3
"""
railway-audit: explain where a Railway bill goes.

Reads your Railway invoices and per-service usage through Railway's public
GraphQL API and prints:

  1. A month-by-month invoice breakdown (RAM / CPU / egress / volumes).
  2. Per-project and per-service usage cost for a billing period.

Authentication (first match wins):
  - RAILWAY_API_TOKEN environment variable (an account token from
    https://railway.com/account/tokens), or
  - the token stored by the Railway CLI in ~/.railway/config.json
    (run `railway login` first).

The token is only sent to backboard.railway.com and is never printed.

Usage:
  python3 audit.py invoices
  python3 audit.py usage --start 2026-11-05T00:00:00Z --end 2026-12-05T00:00:00Z
  python3 audit.py usage --start ... --end ... --json > usage.json

Notes / known limitations:
  - The usage API does not return usage for deleted projects/services or for
    projects that are pending deletion, so per-service totals can be lower
    than the invoice. The invoice view is the source of truth.
  - Unit prices below are Railway's published list prices at the time of
    writing. The invoice view uses the exact prices from the invoice itself.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.request
from collections import defaultdict

API_URL = "https://backboard.railway.com/graphql/v2"

# Usage-API measurement -> USD per unit (list prices).
#   CPU_USAGE       vCPU-minutes   ($20 / vCPU / month)
#   MEMORY_USAGE_GB GB-minutes     ($10 / GB / month)
#   DISK_USAGE_GB   GB-minutes     ($0.15 / GB / month)
#   NETWORK_TX_GB   GB             ($0.05 / GB egress)
#   BACKUP_USAGE_GB GB-minutes     (same as volumes)
USAGE_PRICES = {
    "CPU_USAGE": 0.000463,
    "MEMORY_USAGE_GB": 0.000231,
    "DISK_USAGE_GB": 0.00000347,
    "NETWORK_TX_GB": 0.05,
    "BACKUP_USAGE_GB": 0.00000347,
}

# Stripe product ids seen on Railway invoices -> resource.
INVOICE_PRODUCTS = {
    "prod_JOTOmHla4JviUX": "ram",  # priced per MB-minute
    "prod_JOTOFy3S0VI1Jo": "cpu",  # priced per 1/100 vCPU-minute
    "prod_O2p2tIUcBP0tHe": "egress",  # priced per KB
    "prod_O8W0X1Y5tNIeT3": "volume",  # priced per GB-minute
    "prod_Rl9ZvUZH97LlJt": "plan",  # plan fee (credited against usage)
}

MINUTES_PER_MONTH = 30 * 24 * 60


def load_token() -> str:
    token = os.environ.get("RAILWAY_API_TOKEN")
    if token:
        return token
    path = os.path.expanduser("~/.railway/config.json")
    try:
        with open(path) as f:
            user = json.load(f).get("user", {})
    except FileNotFoundError:
        sys.exit("No RAILWAY_API_TOKEN set and no Railway CLI login found. Run `railway login`.")
    token = user.get("token") or user.get("accessToken")
    if not token:
        sys.exit("Railway CLI config has no token. Run `railway login`.")
    return token


def gql(token: str, query: str, variables: dict | None = None) -> dict:
    body = json.dumps({"query": query, "variables": variables or {}}).encode()
    req = urllib.request.Request(
        API_URL,
        data=body,
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
            "User-Agent": "servera-railway-audit",
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            data = json.load(resp)
    except urllib.error.HTTPError as e:
        sys.exit(f"Railway API error {e.code}: {e.read().decode()[:500]}")
    if data.get("errors"):
        sys.exit(f"Railway API error: {data['errors']}")
    return data["data"]


def workspaces(token: str) -> list[dict]:
    q = """{ me { workspaces { id name plan
              projects { edges { node { id name
                services { edges { node { id name } } } } } } } } }"""
    return gql(token, q)["me"]["workspaces"]


def cmd_invoices(token: str, _args) -> None:
    q = """{ me { workspaces { name customer { invoices {
              periodStart periodEnd total
              items { productId priceDollars quantity } } } } } }"""
    for ws in gql(token, q)["me"]["workspaces"]:
        invoices = ((ws.get("customer") or {}).get("invoices")) or []
        print(f"\nWorkspace: {ws['name']}")
        print(f"{'usage period':<24} {'total':>9} {'RAM':>8} {'avg RAM':>8} {'CPU':>7} "
              f"{'egress':>8} {'egress':>8} {'volumes':>8} {'avg vol':>8}")
        print(f"{'':<24} {'USD':>9} {'USD':>8} {'GB':>8} {'USD':>7} {'USD':>8} {'GB':>8} {'USD':>8} {'GB':>8}")
        for inv in invoices:
            cost: dict[str, float] = defaultdict(float)
            qty: dict[str, float] = defaultdict(float)
            for item in inv["items"]:
                kind = INVOICE_PRODUCTS.get(item["productId"], "other")
                cost[kind] += item["priceDollars"] * item["quantity"]
                qty[kind] += item["quantity"]
            period = f"{inv['periodStart'][:10]}..{inv['periodEnd'][:10]}"
            print(
                f"{period:<24} {inv['total'] / 100:>9.2f} {cost['ram']:>8.2f} "
                f"{qty['ram'] / MINUTES_PER_MONTH / 1000:>8.1f} {cost['cpu']:>7.2f} "
                f"{cost['egress']:>8.2f} {qty['egress'] / 1e6:>8.0f} {cost['volume']:>8.2f} "
                f"{qty['volume'] / MINUTES_PER_MONTH:>8.1f}"
            )


def cmd_usage(token: str, args) -> None:
    wss = workspaces(token)
    project_names, service_names = {}, {}
    for ws in wss:
        for p in ws["projects"]["edges"]:
            project_names[p["node"]["id"]] = p["node"]["name"]
            for s in p["node"]["services"]["edges"]:
                service_names[s["node"]["id"]] = s["node"]["name"]

    q = """query($ws:String!,$s:DateTime!,$e:DateTime!){
             usage(workspaceId:$ws, startDate:$s, endDate:$e,
                   measurements:[CPU_USAGE,MEMORY_USAGE_GB,NETWORK_TX_GB,DISK_USAGE_GB,BACKUP_USAGE_GB],
                   groupBy:[PROJECT_ID,SERVICE_ID]) {
               measurement value tags { projectId serviceId } } }"""
    rows = []
    for ws in wss:
        rows += gql(token, q, {"ws": ws["id"], "s": args.start, "e": args.end})["usage"]

    if args.json:
        json.dump(rows, sys.stdout, indent=1)
        return

    services: dict[tuple, dict[str, float]] = defaultdict(lambda: defaultdict(float))
    projects: dict[str, float] = defaultdict(float)
    for r in rows:
        key = (r["tags"]["projectId"], r["tags"].get("serviceId"))
        cost = r["value"] * USAGE_PRICES[r["measurement"]]
        services[key][r["measurement"]] += r["value"]
        services[key]["cost"] += cost
        projects[key[0]] += cost

    print(f"Estimated usage cost {args.start} .. {args.end}: ${sum(projects.values()):.2f}")
    print("(excludes deleted / pending-deletion projects; see `invoices` for the real bill)\n")
    for pid, c in sorted(projects.items(), key=lambda x: -x[1]):
        print(f"  {project_names.get(pid, pid[:8]):<28} ${c:8.2f}")

    print(f"\n{'project':<20} {'service':<30} {'USD':>8} {'avg vCPU':>9} {'avg RAM GB':>10} {'egress GB':>10}")
    for (pid, sid), m in sorted(services.items(), key=lambda x: -x[1]["cost"]):
        print(
            f"{project_names.get(pid, pid[:8])[:20]:<20} {service_names.get(sid, str(sid)[:8])[:30]:<30} "
            f"{m['cost']:>8.2f} {m['CPU_USAGE'] / MINUTES_PER_MONTH:>9.3f} "
            f"{m['MEMORY_USAGE_GB'] / MINUTES_PER_MONTH:>10.2f} {m['NETWORK_TX_GB']:>10.1f}"
        )


def main() -> None:
    parser = argparse.ArgumentParser(description="Explain where a Railway bill goes.")
    sub = parser.add_subparsers(dest="cmd", required=True)
    sub.add_parser("invoices", help="month-by-month invoice breakdown")
    u = sub.add_parser("usage", help="per-project / per-service usage for a period")
    u.add_argument("--start", required=True, help="ISO 8601, e.g. 2026-11-05T00:00:00Z")
    u.add_argument("--end", required=True, help="ISO 8601, e.g. 2026-12-05T00:00:00Z")
    u.add_argument("--json", action="store_true", help="print raw usage rows as JSON")
    args = parser.parse_args()
    token = load_token()
    {"invoices": cmd_invoices, "usage": cmd_usage}[args.cmd](token, args)


if __name__ == "__main__":
    main()
