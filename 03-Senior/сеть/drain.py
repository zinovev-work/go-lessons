"""SIGTERM во время запроса к известной реплике. Выполняй в папке Compose магазина."""

import json
import subprocess
import sys
import time
import uuid

compose = ["docker", "compose", "-p", sys.argv[1]]
for mode in ("drain", "overrun"):
    name = "s03-drain-" + uuid.uuid4().hex[:12]
    subprocess.run(
        compose + ["run", "-d", "--no-deps", "--name", name, "-p", "127.0.0.1::8080", "app"],
        check=True,
    )
    try:
        address = subprocess.check_output(["docker", "port", name, "8080"], text=True).strip()
        url = "http://" + address + "/products/A"
        subprocess.run(
            ["curl", "-fsS", "--retry", "8", "--retry-connrefused", url],
            check=True,
            stdout=subprocess.DEVNULL,
        )
        client = subprocess.Popen(
            ["curl", "-fsS", "--max-time", "10", url + "?slow=" + mode], stdout=subprocess.PIPE
        )
        for _ in range(50):
            logs = subprocess.check_output(["docker", "logs", name], stderr=subprocess.STDOUT)
            if b"slow request started" in logs:
                break
            time.sleep(0.03)
        else:
            raise TimeoutError("запрос ещё не начался")
        subprocess.run(
            ["docker", "kill", "--signal=TERM", name], check=True, stdout=subprocess.DEVNULL
        )
        data = client.communicate(timeout=12)[0]
        print(mode, "curl", client.returncode, "body", data.decode().strip())
        if mode == "drain" and (client.returncode or json.loads(data)["sku"] != "A"):
            raise ValueError("короткий запрос оборвался")
        if mode == "overrun" and client.returncode == 0:
            raise ValueError("длинный запрос пережил срок завершения")
    finally:
        subprocess.run(["docker", "rm", "-f", name], check=True, stdout=subprocess.DEVNULL)
