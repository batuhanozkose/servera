"""Typical Python clients at their defaults (see ../README.md)."""
import json
import os
import threading
import time

import redis
import sqlalchemy
from psycopg_pool import ConnectionPool

DATABASE_URL, REDIS_URL = os.environ["DATABASE_URL"], os.environ["REDIS_URL"]
lock = threading.Lock()


def out(c, ok, e=None):
    with lock:
        print(json.dumps({"c": c, "t": int(time.time() * 1000), "ok": ok, "e": str(e)[:200] if e else None}), flush=True)


def loop(name, fn):
    def run():
        while True:
            try:
                fn()
                out(name, True)
            except Exception as e:  # noqa: BLE001 - every failure is a data point
                out(name, False, e)
            time.sleep(0.25)

    threading.Thread(target=run, daemon=True).start()


pool = ConnectionPool(DATABASE_URL, kwargs={"connect_timeout": 2}, timeout=2, open=True)


def psycopg_query():
    with pool.connection() as conn:
        conn.execute("select 1")


loop("py-psycopg", psycopg_query)

engine = sqlalchemy.create_engine(DATABASE_URL.replace("postgresql://", "postgresql+psycopg://", 1), connect_args={"connect_timeout": 2})


def sqlalchemy_query():
    with engine.connect() as conn:
        conn.execute(sqlalchemy.text("select 1"))


loop("py-sqlalchemy", sqlalchemy_query)

for kind in ("mysql", "mariadb"):
    url = os.environ.get(kind.upper() + "_URL")
    if url:
        my = sqlalchemy.create_engine(url.replace("mysql://", "mysql+pymysql://", 1), connect_args={"connect_timeout": 2})

        def my_query(my=my):
            with my.connect() as conn:
                conn.execute(sqlalchemy.text("select 1"))

        loop("py-sqlalchemy-" + kind, my_query)

r = redis.Redis.from_url(REDIS_URL, socket_timeout=2, socket_connect_timeout=2)
loop("py-redis", r.ping)

while True:
    time.sleep(3600)
