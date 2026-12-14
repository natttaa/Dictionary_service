"""Generate bounded, concurrent dictionary traffic after both services are ready."""

import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from itertools import repeat
import time
from urllib.error import HTTPError, URLError
from urllib.request import HTTPRedirectHandler, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def request_status(url, timeout):
    try:
        with build_opener(NoRedirect()).open(url, timeout=timeout) as response:
            return response.status
    except HTTPError as error:
        with error:
            return error.code
    except (URLError, OSError):
        return "network_error"


def wait_until_ready(urls, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        for url in urls:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or request_status(url + "/readyz", min(2, remaining)) != 200:
                break
        else:
            return
        time.sleep(max(0, min(1, deadline - time.monotonic())))
    raise SystemExit("Readiness timeout: expected HTTP 200 from both /readyz endpoints")


def worker(url, deadline, interval):
    statuses = Counter()
    while (started := time.monotonic()) < deadline:
        statuses[request_status(url, min(5, deadline - started))] += 1
        delay = min(interval - (time.monotonic() - started), deadline - time.monotonic())
        if delay > 0:
            time.sleep(delay)
    return statuses


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--service1", default="http://127.0.0.1:8081")
    parser.add_argument("--service2", default="http://127.0.0.1:8083")
    parser.add_argument("--duration", type=int, default=240, help="load duration in seconds")
    parser.add_argument("--ready-timeout", type=int, default=60, help="readiness deadline in seconds")
    parser.add_argument("--workers", type=int, default=4, help="parallel workers through service1")
    parser.add_argument("--interval-ms", type=int, default=200, help="minimum interval per worker")
    args = parser.parse_args()
    if min(args.duration, args.ready_timeout, args.workers, args.interval_ms) <= 0:
        parser.error("duration, readiness timeout, workers and interval must be positive")

    service1, service2 = (url.rstrip("/") for url in (args.service1, args.service2))
    print("Waiting for both services to return HTTP 200 on /readyz", flush=True)
    wait_until_ready((service1, service2), args.ready_timeout)
    print("Both services ready. Sending GET /api/v1/topics through service1", flush=True)
    deadline = time.monotonic() + args.duration
    url = service1 + "/api/v1/topics"
    totals = Counter()
    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        for statuses in pool.map(worker, repeat(url, args.workers), repeat(deadline),
                                 repeat(args.interval_ms / 1000)):
            totals.update(statuses)
    for status, count in sorted(totals.items(), key=lambda item: str(item[0])):
        print(f"{status}: {count}")


if __name__ == "__main__":
    main()
