"""Проверить восстановление экрана после остановки SSE-реплики на одном журнале."""

import argparse
from contextlib import ExitStack, closing
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
from threading import Event, Thread
import time
from urllib.request import Request, urlopen


def event(stream):
    while True:
        line = stream.readline()
        if not line:
            raise EOFError("реплика закрыла поток")
        if line.startswith(b"data: "):
            return json.loads(line[6:])


def acknowledge(url, frame):
    data = json.dumps({key: frame[key] for key in ("version", "subscriber")}).encode()
    with urlopen(Request(url + "/ack", data=data), timeout=4) as response:
        if response.status != 204:
            raise RuntimeError("ack")


def pair(frame):
    return frame["version"], frame["amount"]


def snapshot(url):
    with urlopen(url + "/snapshot", timeout=4) as response:
        return json.load(response)


def replica(stack, path):
    p = subprocess.Popen(
        [sys.executable, Path(__file__).with_name("feed.py"), path],
        stdout=subprocess.PIPE,
        text=True,
    )

    def stop():
        if p.poll() is None:
            p.terminate()
        p.wait(timeout=5)
        p.stdout.close()

    stack.callback(stop)
    return p, "http://127.0.0.1:" + str(int(p.stdout.readline()))


def append(db, amount):
    with db:
        db.execute("INSERT INTO events(amount) VALUES(?)", (amount,))


def run(project, seconds, skip_snapshot, skip_replay):
    initial = 10 if project == "marketplace" else 106927
    with tempfile.TemporaryDirectory() as folder, ExitStack() as stack:
        path = Path(folder) / "journal.db"
        db = stack.enter_context(closing(sqlite3.connect(path)))
        db.execute("PRAGMA journal_mode=WAL")
        db.execute("CREATE TABLE events(version INTEGER PRIMARY KEY,amount INTEGER NOT NULL)")
        append(db, initial)
        first, a = replica(stack, path)
        _, b = replica(stack, path)
        finished = Event()
        stopped = Event()
        with urlopen(a + "/events", timeout=6) as stream:
            screen = event(stream)
            print("initial", pair(screen), flush=True)
            start = time.monotonic()

            def publish():
                try:
                    with closing(sqlite3.connect(path)) as writer:
                        for number in range(1, seconds * 10 + 1):
                            if stopped.wait(max(0, start + number / 10 - time.monotonic())):
                                return
                            # Колебания абсолютной величины, запас всегда неотрицателен.
                            append(writer, initial - number % 10)
                finally:
                    finished.set()

            writer = Thread(target=publish)
            writer.start()
            peak = 0
            applied = 0
            try:
                while not finished.is_set():
                    time.sleep(1)  # Искусственно медленная отрисовка на стороне клиента.
                    acknowledge(a, screen)
                    screen = event(stream)
                    applied += 1
                    peak = max(peak, screen["pending"])
            finally:
                stopped.set()
                writer.join()
            expected = db.execute("SELECT COUNT(*)-1 FROM events").fetchone()[0]
            if expected != seconds * 10 or peak != 4:
                raise AssertionError(f"измерение: published={expected}, peak={peak}")
            print(
                f"slow published={expected} rendered={applied} peak={peak} seconds={seconds} screen={pair(screen)}"
            )
            first.terminate()
            first.wait(timeout=5)

        append(db, 7)
        try:
            snapshot(a)
        except OSError:
            print("offline last_seen", pair(screen))
        else:
            raise AssertionError("старая реплика отвечает")

        baseline = snapshot(b)
        if not skip_snapshot:
            screen = baseline
        if pair(screen) != pair(baseline):
            raise SystemExit("экран пропустил снимок при переподключении")

        # Эту запись фиксируем строго между GET снимка и открытием SSE.
        append(db, 0)
        if not skip_replay:
            req = Request(b + "/events", headers={"Last-Event-ID": str(baseline["version"])})
            with urlopen(req, timeout=6) as stream:
                confirmed = event(stream)
                if pair(confirmed) != pair(baseline):
                    raise AssertionError("другая начальная версия")
                acknowledge(b, confirmed)
                screen = event(stream)
                if screen["version"] != baseline["version"] + 1:
                    raise AssertionError("пропуск при чтении журнала")
                acknowledge(b, screen)
        else:
            # Дефект на клиенте: начинает слушать с текущего хвоста и отбрасывает
            # первый кадр как якобы уже показанный. Позднейших событий нет.
            with urlopen(b + "/events", timeout=6) as stream:
                event(stream)

        truth = pair(snapshot(b))
        owner = db.execute(
            "SELECT version,amount FROM events ORDER BY version DESC LIMIT 1"
        ).fetchone()
        print("screen", pair(screen), "HTTP", truth, "journal", owner)
        if pair(screen) != owner or pair(screen) != truth or truth[1] != 0:
            raise SystemExit("экран пропустил обновление при переподключении")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["marketplace", "investor"])
    cli.add_argument("--seconds", type=int, default=2)
    cli.add_argument("--skip-snapshot", action="store_true")
    cli.add_argument("--skip-replay", action="store_true")
    args = cli.parse_args()
    if args.seconds < 1:
        cli.error("--seconds должно быть положительным")
    run(args.project, args.seconds, args.skip_snapshot, args.skip_replay)
