"""SSE-витрина. Один отправленный кадр ждёт подтверждения от приложения клиента."""

import argparse
from collections import deque
from contextlib import closing
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sqlite3
from threading import Condition, Event, Lock, Thread
import uuid


class Subscriber:
    def __init__(self):
        self.cv = Condition()
        self.pending = deque(maxlen=4)
        self.peak = 0
        self.sent = 0
        self.acked = 0
        self.stopped = Event()

    def put(self, version, amount):
        with self.cv:
            # Все кадры содержат абсолютное значение. Переполнение вытесняет старейшее.
            self.pending.append((version, amount))
            self.peak = max(self.peak, len(self.pending))
            self.cv.notify_all()


def serve(path):
    subscribers = {}
    registry_lock = Lock()

    def database():
        return closing(sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True))

    class Feed(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            pass

        def do_POST(self):
            if self.path != "/ack":
                self.send_error(404)
                return
            try:
                payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                with registry_lock:
                    state = subscribers[payload["subscriber"]]
                with state.cv:
                    if payload["version"] != state.sent:
                        self.send_error(409)
                        return
                    state.acked = state.sent
                    state.cv.notify_all()
            except (KeyError, ValueError, TypeError):
                self.send_error(400)
                return
            self.send_response(204)
            self.end_headers()

        def do_GET(self):
            with database() as db:
                latest = db.execute(
                    "SELECT version,amount FROM events ORDER BY version DESC LIMIT 1"
                ).fetchone()
                if self.path == "/snapshot":
                    body = json.dumps(dict(zip(("version", "amount"), latest))).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.end_headers()
                    self.wfile.write(body)
                    return
                if self.path != "/events":
                    self.send_error(404)
                    return
                last_id = self.headers.get("Last-Event-ID")
                initial = latest
                if last_id is not None:
                    try:
                        initial = db.execute(
                            "SELECT version,amount FROM events WHERE version=?", (int(last_id),)
                        ).fetchone()
                    except ValueError:
                        self.send_error(400)
                        return
                    if initial is None:
                        self.send_error(409, "snapshot required")
                        return

            token = uuid.uuid4().hex
            state = Subscriber()
            with registry_lock:
                subscribers[token] = state

            def tail():
                cursor = initial[0]
                with database() as db:
                    while not state.stopped.wait(0.01):
                        rows = db.execute(
                            "SELECT version,amount FROM events WHERE version>? "
                            "ORDER BY version LIMIT 64",
                            (cursor,),
                        ).fetchall()
                        for cursor, amount in rows:
                            state.put(cursor, amount)

            producer = Thread(target=tail)
            producer.start()
            try:
                self.connection.settimeout(4)
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                version, amount = initial
                while True:
                    with state.cv:
                        state.sent = version
                        data = dict(
                            version=version, amount=amount, pending=state.peak, subscriber=token
                        )
                    self.wfile.write(
                        f"id: {version}\nevent: snapshot\ndata: {json.dumps(data)}\n\n".encode()
                    )
                    self.wfile.flush()
                    with state.cv:
                        # Если клиент ушёл молча, тайм-аут освободит ресурсы подписки.
                        if not state.cv.wait_for(lambda: state.acked == version, timeout=4):
                            break
                        if not state.cv.wait_for(lambda: bool(state.pending), timeout=5):
                            break
                        version, amount = state.pending.pop()
                        state.pending.clear()
            except (OSError, TimeoutError):
                pass
            finally:
                state.stopped.set()
                producer.join()
                with registry_lock:
                    del subscribers[token]

    with ThreadingHTTPServer(("127.0.0.1", 0), Feed) as server:
        print(server.server_port, flush=True)
        server.serve_forever()


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("db", type=Path)
    serve(cli.parse_args().db)
