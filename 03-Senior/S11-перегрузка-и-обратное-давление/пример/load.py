"""Python 3.9+. Двадцать одновременных намерений, один HTTP-источник."""

import argparse
import collections
import concurrent.futures
import http.client
import math
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("project", choices=("shop", "invest"))
parser.add_argument("policy", choices=("nested", "single", "limited"))
args = parser.parse_args()
stats = collections.Counter()
lock = threading.Lock()
slots = threading.BoundedSemaphore(4)
admission = threading.BoundedSemaphore(4)

applied = {}
unavailable_until = 0


class Server(ThreadingHTTPServer):
    request_queue_size = 64
    daemon_threads = False


class Source(BaseHTTPRequestHandler):
    def do_POST(self):
        key = self.path[1:]
        with lock:
            stats["calls"] += 1
        if key == "invalid":
            status = 400
        elif not slots.acquire(blocking=False):
            status = 503
        else:
            try:
                # В начале окна четыре медленных обращения занимают все слоты.
                if time.monotonic() < unavailable_until:
                    with lock:
                        stats["active"] += 1
                    time.sleep(max(0, unavailable_until - time.monotonic()))
                    with lock:
                        stats["active"] -= 1
                    status = 503
                else:
                    with lock:
                        applied.setdefault(key, -2 if args.project == "shop" else 70)
                    status = 200
            finally:
                slots.release()
        self.send_response(status)
        self.end_headers()

    def log_message(self, *args):
        pass


def attempt(port, key):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=0.2)
    try:
        conn.request("POST", "/" + key)
        return conn.getresponse().status
    except OSError:
        return 504
    finally:
        conn.close()


def call(port, key, budgets):
    if not budgets:
        return attempt(port, key)
    for _ in range(budgets[0]):
        status = call(port, key, budgets[1:])
        if status < 500:
            break
    return status


def customer(barrier, port, key):
    barrier.wait()
    started = time.monotonic()
    if args.policy == "limited" and not admission.acquire(blocking=False):
        return 429, time.monotonic() - started
    try:
        status = call(port, key, (3, 3, 3) if args.policy == "nested" else (1, 1, 3))
        return status, time.monotonic() - started
    finally:
        if args.policy == "limited":
            admission.release()


with Server(("127.0.0.1", 0), Source) as server:
    port = server.server_port
    t = threading.Thread(target=server.serve_forever)
    t.start()
    try:
        cpu_start = time.process_time()
        start = time.monotonic()
        unavailable_until = start + 5
        keys = [str(i) for i in range(20)]
        with concurrent.futures.ThreadPoolExecutor(20) as pool:
            barrier = threading.Barrier(20)
            results = list(pool.map(lambda key: customer(barrier, port, key), keys))
        statuses = [status for status, _ in results]
        durations = sorted(duration * 1000 for _, duration in results)
        print(
            "completed_ok=%d p95_all_ms=%.1f p99_all_ms=%.1f cpu_ms=%.1f"
            % (
                statuses.count(200),
                durations[math.ceil(0.95 * len(results)) - 1],
                durations[-1],
                1000 * (time.process_time() - cpu_start),
            )
        )
        print(
            "inputs=20 calls=%d outcomes=%s"
            % (stats["calls"], dict(sorted(collections.Counter(statuses).items())))
        )
        while True:
            with lock:
                if time.monotonic() >= unavailable_until and stats["active"] == 0:
                    break
            time.sleep(0.01)
        print(
            "drained_ms=%d in_flight=%d"
            % (round(1000 * (time.monotonic() - start)), stats["active"])
        )
        for key in keys:
            if attempt(port, key) != 200:
                raise RuntimeError("источник не восстановился")
        before = stats["calls"]
        assert call(port, "invalid", (3, 3, 3)) == 400
        assert stats["calls"] - before == 1, "повтор постоянной ошибки"
        assert applied == {k: (-2 if args.project == "shop" else 70) for k in keys}
        print(
            "invalid_calls=%d records=%d delta=%d"
            % (stats["calls"] - before, len(applied), sum(applied.values()))
        )
    finally:
        server.shutdown()
        t.join()
