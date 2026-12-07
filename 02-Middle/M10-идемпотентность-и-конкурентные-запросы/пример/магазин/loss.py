"""Forward one local order and close the client connection after the API reply."""
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, HTTPServer

class DropReply(BaseHTTPRequestHandler):
    def do_POST(self):
        upstream = HTTPConnection("127.0.0.1", 8080, timeout=5)
        try:
            body = self.rfile.read(int(self.headers["Content-Length"]))
            headers = {k: self.headers[k] for k in ("Authorization", "Idempotency-Key", "Content-Type")}
            upstream.request("POST", self.path, body, headers)
            result = upstream.getresponse()
            print(result.status, result.getheader("Content-Type"),
                  result.getheader("Location"), result.read().decode().strip(), flush=True)
        finally:
            upstream.close()
            self.close_connection = True

with HTTPServer(("127.0.0.1", 8092), DropReply) as server:
    print("ready", flush=True)
    server.handle_request()
