#!/usr/bin/env python3
"""A fake Railway GraphQL API for scripts/import-test.sh.

It answers the three queries the importer makes (projects, project, environment config) with a
project shaped like a real one: two environments that share one app (on different branches) and
otherwise have services of their own. All values are made up.

Usage: fake-railway.py PORT
"""
import json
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


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        q, var = body["query"], body.get("variables") or {}
        envs = {"edges": [{"node": {"id": DEV, "name": "development"}}, {"node": {"id": PROD, "name": "production"}}]}
        svcs = {"edges": [{"node": {"id": k, "name": v, "icon": ""}} for k, v in SERVICES.items()]}
        if "projects" in q:
            data = {"projects": {"edges": [{"node": {"id": PROJECT, "name": "Webapp", "description": "", "environments": envs, "services": svcs}}]}}
        elif "project(" in q:
            data = {"project": {"id": PROJECT, "name": "Webapp", "description": "", "environments": envs, "services": svcs}}
        elif "environment(" in q:
            data = {"environment": {"config": CONFIG[var["id"]]}}
        else:
            data = None
        out = json.dumps({"data": data} if data else {"errors": [{"message": "unsupported query"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)


HTTPServer(("0.0.0.0", int(sys.argv[1])), Handler).serve_forever()
