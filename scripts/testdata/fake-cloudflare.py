#!/usr/bin/env python3
"""A fake Cloudflare v4 API for scripts/cloudflare-test.sh and local development.

Enough of the API for setting up domains (ADR 0023): zones, and DNS records per zone (list by
name, get, create, update, delete), with Cloudflare's rule that a CNAME cannot share its name with
A, AAAA or CNAME records. Accepts only the token "good-token". All data is made up and lives in
memory; GET /_state shows it, POST /_reset puts the seed back.

Usage: fake-cloudflare.py PORT
"""
import copy
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs, urlparse

ZONES = [{"id": "zone-example", "name": "example.com"}, {"id": "zone-shop", "name": "shop.example.net"}]
SEED = {
    "rec-1": {"id": "rec-1", "type": "CNAME", "name": "api.example.com", "content": "abc123.up.railway.app", "proxied": True, "ttl": 1},
    "rec-2": {"id": "rec-2", "type": "TXT", "name": "api.example.com", "content": "railway-verify=abc123", "proxied": False, "ttl": 1},
    "rec-3": {"id": "rec-3", "type": "A", "name": "www.example.com", "content": "66.33.22.11", "proxied": False, "ttl": 1},
    "rec-4": {"id": "rec-4", "type": "MX", "name": "example.com", "content": "mail.example.com", "proxied": False, "ttl": 1},
    "rec-5": {"id": "rec-5", "type": "CNAME", "name": "staging.example.com", "content": "def456.up.railway.app", "proxied": True, "ttl": 1},
}
state = {"records": copy.deepcopy(SEED), "next": 100}
ADDRESS = {"A", "AAAA", "CNAME"}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send(self, status, body):
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def ok(self, result):
        self.send(200, {"success": True, "errors": [], "messages": [], "result": result})

    def fail(self, status, code, message):
        self.send(status, {"success": False, "errors": [{"code": code, "message": message}], "messages": [], "result": None})

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        return json.loads(self.rfile.read(n) or b"{}")

    def route(self, method):
        url = urlparse(self.path)
        parts = [p for p in url.path.split("/") if p]
        if parts == ["_state"]:
            return self.ok(sorted(state["records"].values(), key=lambda r: r["id"]))
        if parts == ["_reset"]:
            state["records"], state["next"] = copy.deepcopy(SEED), 100
            return self.ok(None)
        if self.headers.get("Authorization") != "Bearer good-token":
            return self.fail(403, 9109, "Invalid access token")
        if parts == ["zones"] and method == "GET":
            return self.ok(ZONES)
        if len(parts) < 3 or parts[0] != "zones" or parts[2] != "dns_records":
            return self.fail(404, 7000, "No route for that URI")
        zone = next((z for z in ZONES if z["id"] == parts[1]), None)
        if zone is None:
            return self.fail(404, 7003, "Could not route to /zones/" + parts[1])
        records = state["records"]
        in_zone = lambda r: r["name"] == zone["name"] or r["name"].endswith("." + zone["name"])
        if len(parts) == 3 and method == "GET":
            name = parse_qs(url.query).get("name", [None])[0]
            return self.ok([r for r in records.values() if in_zone(r) and (name is None or r["name"] == name)])
        if len(parts) == 4 and method == "GET":
            rec = records.get(parts[3])
            return self.ok(rec) if rec else self.fail(404, 81044, "Record does not exist.")
        if (len(parts) == 3 and method == "POST") or (len(parts) == 4 and method == "PUT"):
            rec = self.body()
            rid = parts[3] if len(parts) == 4 else None
            if rid and rid not in records:
                return self.fail(404, 81044, "Record does not exist.")
            for other in records.values():
                if other["id"] != rid and other["name"] == rec.get("name") and rec.get("type") in ADDRESS and other["type"] in ADDRESS \
                        and "CNAME" in (rec.get("type"), other["type"]):
                    return self.fail(400, 81053, "An A, AAAA, or CNAME record with that host already exists.")
            if not rid:
                state["next"] += 1
                rid = "rec-%d" % state["next"]
            rec = {"id": rid, "type": rec["type"], "name": rec["name"], "content": rec["content"],
                   "proxied": bool(rec.get("proxied")), "ttl": rec.get("ttl", 1)}
            records[rid] = rec
            return self.ok(rec)
        if len(parts) == 4 and method == "DELETE":
            if records.pop(parts[3], None) is None:
                return self.fail(404, 81044, "Record does not exist.")
            return self.ok({"id": parts[3]})
        return self.fail(405, 7001, "Method not allowed")

    def do_GET(self):
        self.route("GET")

    def do_POST(self):
        self.route("POST")

    def do_PUT(self):
        self.route("PUT")

    def do_DELETE(self):
        self.route("DELETE")


if __name__ == "__main__":
    HTTPServer(("0.0.0.0", int(sys.argv[1])), Handler).serve_forever()
