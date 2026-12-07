"""Локальный origin и общий HTTP-кэш с двумя маршрутами. Python 3.9+."""

import argparse
import hashlib
from collections import Counter
from contextlib import contextmanager
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
from time import monotonic


def get(port, path, headers=None):
    client = HTTPConnection("127.0.0.1", port, timeout=3)
    try:
        client.request("GET", path, headers=headers or {})
        result = client.getresponse()
        return result.status, dict(result.getheaders()), result.read()
    finally:
        client.close()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        pass

    def reply(self, code, headers, body):
        self.send_response(code)
        for name, value in headers.items():
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(body)


@contextmanager
def serving(handler):
    with ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.server_port
        finally:
            server.shutdown()
            thread.join()


def experiment(project, broken):
    counts = Counter()
    assets = {"/style.v1.css": b"body {color: navy}"}
    page = "/orders/me" if project == "marketplace" else "/portfolio/me"
    personal = (
        {"A": b"order O7", "B": b"order O8"}
        if project == "marketplace"
        else {"A": b"P1=106927", "B": b"P2=50000"}
    )
    version = 1
    public_value = "/public/stock" if project == "marketplace" else "/public/quote"
    observation = b'{"version":1,"value":10}'
    age_offset = 0

    class Origin(Handler):
        def do_GET(self):
            counts[self.path] += 1
            policy = "private, no-store"
            if self.path == page:
                body = personal.get(self.headers.get("X-Demo-Session"))
                if body is None:
                    return self.reply(401, {"Cache-Control": policy}, b"")
            elif self.path == "/":
                body = f'<link rel="stylesheet" href="/style.v{version}.css">'.encode()
            elif self.path == public_value:
                if observation is None:
                    return self.reply(503, {"Cache-Control": "no-store"}, b"source unavailable")
                policy = "public, max-age=60"
                body = observation
            elif self.path in assets:
                body = assets[self.path]
                policy = "public, max-age=60"
            else:
                return self.reply(404, {"Cache-Control": "no-store"}, b"")
            tag = '"' + hashlib.sha256(body).hexdigest() + '"'
            headers = {"Cache-Control": policy, "ETag": tag}
            if tag == self.headers.get("If-None-Match"):
                return self.reply(304, headers, b"")
            self.reply(200, headers, body)

    cache = {}
    with serving(Origin) as origin:

        class Edge(Handler):
            def do_GET(self):
                item = cache.get(self.path)
                public_path = self.path in ("/style.v1.css", "/style.v2.css", public_value)
                now = monotonic() + age_offset
                hit = item is not None and now - item[0] < 60 and public_path
                if hit:
                    stored_at, status, headers, body = item
                    headers = {**headers, "Age": str(int(now - stored_at))}
                else:
                    forwarded = {
                        k: self.headers[k]
                        for k in ("X-Demo-Session", "If-None-Match")
                        if k in self.headers
                    }
                    status, raw, body = get(origin, self.path, forwarded)
                    headers = {k: v for k, v in raw.items() if k in ("Cache-Control", "ETag")}
                    if (
                        public_path
                        and status == 200
                        and headers.get("Cache-Control") == "public, max-age=60"
                    ):
                        cache[self.path] = now, status, headers, body
                if hit and self.headers.get("If-None-Match") == headers["ETag"]:
                    status, body = 304, b""
                self.reply(status, {**headers, "X-Cache": "HIT" if hit else "MISS"}, body)

        with serving(Edge) as edge:
            _, _, old_html = get(edge, "/")
            asset = "/style.v1.css"
            a = get(edge, asset)
            age_offset += 20
            b = get(edge, asset)
            assert 20 <= int(b[1]["Age"]) < 60
            assert a[2] == b[2] == assets[asset] and counts[asset] == 1
            print("static", a[1]["X-Cache"], b[1]["X-Cache"], "origin", counts[asset])
            code, conditional, body = get(edge, asset, {"If-None-Match": a[1]["ETag"]})
            assert (code, body) == (304, b"")
            assert counts[asset] == 1 and 20 <= int(conditional["Age"]) < 60
            print("conditional", code, "bytes", len(body), "origin", counts[asset], "age_s", conditional["Age"])
            for session in ("A", "B", "A", "B"):
                code, headers, body = get(edge, page, {"X-Demo-Session": session})
                assert (code, body, headers["X-Cache"]) == (200, personal[session], "MISS")
            print(
                "personal", personal["A"].decode(), personal["B"].decode(), "origin", counts[page]
            )
            assets["/style.v2.css"] = b"body {color: green}"
            version = 2
            if broken:
                del assets[asset]
            assert b"style.v1.css" in old_html and b"style.v2.css" in get(edge, "/")[2]
            assert get(edge, "/style.v2.css")[2] == assets["/style.v2.css"]
            warm = get(edge, asset)[0]
            cache.clear()  # новый узел без предыдущей версии
            cold = get(edge, asset)[0]
            print("old-html warm", warm, "cold", cold)
            original = get(edge, public_value)[2]
            observation = b'{"version":2,"value":0}'
            stale = get(edge, public_value)
            direct = get(origin, public_value)
            assert stale[2] == original and stale[1]["X-Cache"] == "HIT"
            assert direct[2] == observation and stale[2] != direct[2]
            print("before expiry", stale[2].decode(), "origin", direct[2].decode())
            # Детальные границы TTL проверяем без минутного сна.
            age_offset += 61
            fresh = get(edge, public_value)
            assert fresh[0] == 200 and fresh[2] == observation and fresh[1]["X-Cache"] == "MISS"
            observation = None
            age_offset += 61
            missing = get(edge, public_value)
            assert missing[0] == 503 and missing[2] == b"source unavailable"
            print(
                "after expiry", fresh[2].decode(), "after outage", missing[0], missing[2].decode()
            )
            if cold != 200:
                raise SystemExit("старый HTML потерял таблицу стилей на холодном узле")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project", choices=["marketplace", "investor"])
    parser.add_argument("--remove-v1", action="store_true")
    args = parser.parse_args()
    experiment(args.project, args.remove_v1)
