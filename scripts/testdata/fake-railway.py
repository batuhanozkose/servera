#!/usr/bin/env python3
"""A fake Railway GraphQL API for scripts/import-test.sh and scripts/migration-test.sh.

It answers the queries the importer makes (projects, project, environment config) with a project
shaped like a real one: two environments that share one app (on different branches) and otherwise
have services of their own. A second project, "Shop", is for the move: one app with a custom domain
and a Postgres whose TCP proxy leads to SHOP_PG (host:port, a real database), in production and in
staging, with the calls the cutover makes (TCP proxies, a service's active deployments, stopping and redeploying them).
GET /_state says what was called. All values are made up.

Usage: fake-railway.py PORT
"""
import json
import os
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

PROJECT = "proj-1"
PROD, DEV = "env-prod", "env-dev"
SERVICES = {
    "svc-app": "webapp",
    "svc-worker": "webapp-worker",
    "svc-pg": "Postgres",
    "svc-redis": "Redis",
    "svc-pg-dev": "Postgres-dev",
    "svc-mcp-dev": "MCP",
}


def pg(password):
    return {
        "source": {"image": "ghcr.io/railwayapp-templates/postgres-ssl:18"},
        "variables": {
            "POSTGRES_USER": {"value": "postgres"},
            "POSTGRES_PASSWORD": {"value": password},
            "POSTGRES_DB": {"value": "railway"},
            "PGDATA": {"value": "/var/lib/postgresql/data/pgdata"},
            "DATABASE_URL": {"value": "postgresql://postgres:${{POSTGRES_PASSWORD}}@${{RAILWAY_PRIVATE_DOMAIN}}:5432/railway"},
        },
        "volumeMounts": {"vol": {"mountPath": "/var/lib/postgresql/data"}},
    }


def app(branch, db, extra=None):
    v = {"DATABASE_URL": {"value": "${{" + db + ".DATABASE_URL}}"}, "NODE_ENV": {"value": "production" if branch == "main" else "development"}}
    v.update(extra or {})
    return {
        "source": {"repo": "example/webapp", "branch": branch},
        "build": {"builder": "RAILPACK"},
        "deploy": {"startCommand": "npm start"},
        "networking": {"serviceDomains": {"x.up.railway.app": {"port": 3000}}},
        "variables": v,
    }


CONFIG = {
    PROD: {
        "sharedVariables": {"APP_NAME": {"value": "webapp"}},
        "services": {
            "svc-app": app("main", "Postgres", {"REDIS_URL": {"value": "${{Redis.REDIS_URL}}"}}),
            "svc-worker": {**app("main", "Postgres"), "networking": {}},
            "svc-pg": pg("prod-secret"),
            "svc-redis": {"source": {"image": "redis:8.2.9"}, "variables": {"REDIS_PASSWORD": {"value": "r"}, "REDIS_URL": {"value": "redis://default:r@redis.railway.internal:6379"}}},
        },
    },
    DEV: {
        "sharedVariables": {},
        "services": {
            "svc-app": app("development", "Postgres-dev"),
            "svc-pg-dev": pg("dev-secret"),
            "svc-mcp-dev": {**app("development", "Postgres-dev"), "networking": {}},
        },
    },
}


SHOP, SHOP_ENV, SHOP_STAGING = "proj-shop", "env-shop", "env-shop-staging"
SHOP_SERVICES = {"svc-shop-web": "shop", "svc-shop-pg": "Postgres"}


def shop_config(domain, address):
    return {
        "sharedVariables": {},
        "services": {
            "svc-shop-web": {
                "source": {"image": "traefik/whoami:v1.10"},
                "networking": {"customDomains": {domain: {"port": 80}}, "serviceDomains": {address: {"port": 80}}},
                "variables": {"DATABASE_URL": {"value": "${{Postgres.DATABASE_URL}}"}},
            },
            "svc-shop-pg": pg("shop-secret"),
        },
    }


SHOP_CONFIG = {
    SHOP_ENV: shop_config("api.example.com", "shop-production.up.railway.app"),
    SHOP_STAGING: shop_config("staging.example.com", "shop-staging.up.railway.app"),
}
DEPLOYMENTS = {SHOP_ENV: "dep-web", SHOP_STAGING: "dep-web-staging"}
STATE = {"proxy": [], "patches": 0, "stopped": [], "redeployed": []}  # proxy: the environments with one


def shop(q, var):
    env = var.get("e")
    if "tcpProxies" in q:
        host, port = os.environ.get("SHOP_PG", "host.docker.internal:55432").split(":")
        on = env in STATE["proxy"] and var.get("s") == "svc-shop-pg"
        return {"tcpProxies": [{"applicationPort": 5432, "domain": host, "proxyPort": int(port), "deletedAt": None}] if on else []}
    if "environmentPatchCommit" in q:
        STATE["patches"] += 1
        proxies = var["p"]["services"]["svc-shop-pg"]["networking"]["tcpProxies"]
        STATE["proxy"] = [e for e in STATE["proxy"] if e != env] + ([env] if proxies["5432"] is not None else [])
        return {"environmentPatchCommit": "commit"}
    if "serviceInstance(" in q:
        running = var["s"] == "svc-shop-web" and DEPLOYMENTS[env] not in STATE["stopped"]
        return {"serviceInstance": {"activeDeployments": [{"id": DEPLOYMENTS[env], "status": "SUCCESS"}] if running else []}}
    if "deploymentStop" in q:
        STATE["stopped"].append(var["id"])
        return {"deploymentStop": True}
    if "deploymentRedeploy" in q:
        STATE["stopped"] = [x for x in STATE["stopped"] if x != var["id"]]
        STATE["redeployed"].append(var["id"])
        return {"deploymentRedeploy": {"id": var["id"] + "-again"}}
    return None


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        out = json.dumps(STATE).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        q, var = body["query"], body.get("variables") or {}
        envs = {"edges": [{"node": {"id": DEV, "name": "development"}}, {"node": {"id": PROD, "name": "production"}}]}
        svcs = {"edges": [{"node": {"id": k, "name": v, "icon": ""}} for k, v in SERVICES.items()]}
        shop_envs = {"edges": [{"node": {"id": SHOP_STAGING, "name": "staging"}}, {"node": {"id": SHOP_ENV, "name": "production"}}]}
        shop_svcs = {"edges": [{"node": {"id": k, "name": v, "icon": ""}} for k, v in SHOP_SERVICES.items()]}
        if "projects" in q:
            data = {"projects": {"edges": [
                {"node": {"id": PROJECT, "name": "Webapp", "description": "", "environments": envs, "services": svcs}},
                {"node": {"id": SHOP, "name": "Shop", "description": "", "environments": shop_envs, "services": shop_svcs}},
            ]}}
        elif "project(" in q and var.get("id") == SHOP:
            data = {"project": {"id": SHOP, "name": "Shop", "description": "", "environments": shop_envs, "services": shop_svcs}}
        elif "project(" in q:
            data = {"project": {"id": PROJECT, "name": "Webapp", "description": "", "environments": envs, "services": svcs}}
        elif "environment(" in q and var.get("id") in SHOP_CONFIG:
            data = {"environment": {"config": SHOP_CONFIG[var["id"]]}}
        elif "environment(" in q:
            data = {"environment": {"config": CONFIG[var["id"]]}}
        else:
            data = shop(q, var)
        out = json.dumps({"data": data} if data else {"errors": [{"message": "unsupported query"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)


HTTPServer(("0.0.0.0", int(sys.argv[1])), Handler).serve_forever()
