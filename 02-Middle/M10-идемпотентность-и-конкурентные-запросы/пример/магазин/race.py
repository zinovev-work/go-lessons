from concurrent.futures import ThreadPoolExecutor
from http.client import HTTPConnection
from threading import Barrier
import json

start = Barrier(2)
def buy():
    conn = HTTPConnection("127.0.0.1", 8080, timeout=10)
    try:
        start.wait()
        conn.request("POST", "/orders", '{"sku":"B","quantity":1}',
                     {"Content-Type":"application/json", "Authorization":"Bearer demo", "Idempotency-Key":"k8"})
        res = conn.getresponse()
        return res.status,res.getheader("Content-Type"),res.getheader("Location"),json.loads(res.read())
    finally:
        conn.close()

with ThreadPoolExecutor(2) as pool:
    jobs = [pool.submit(buy) for _ in range(2)]
    results = [job.result() for job in jobs]
for line in results:
    print(*line)
assert results[0]==results[1] and results[0][0:2]==(201,"application/json")
