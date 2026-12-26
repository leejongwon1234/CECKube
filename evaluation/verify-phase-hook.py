"""Drive an actual LD_PRELOAD hook against a controlled local Phase Daemon ABI."""

import argparse
import mmap
import os
from pathlib import Path
import select
import socket
import struct
import subprocess
import tempfile
import threading
import time


PERIOD_NS = 100_000_000
PROBE = r"""
#define _POSIX_C_SOURCE 200809L
#include <stdio.h>
#include <time.h>

int main(void) {
    struct timespec nominal, actual;
    if (clock_gettime(CLOCK_MONOTONIC, &nominal) != 0) return 1;
    for (int i = 0; i < 5; ++i) {
        if (getchar() == EOF) return 2;
        if (clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, &nominal, NULL) != 0) return 3;
        if (clock_gettime(CLOCK_MONOTONIC, &actual) != 0) return 4;
        printf("%ld\n", actual.tv_nsec / 1000 % 100000);
        fflush(stdout);
        nominal.tv_nsec += 100000000L;
        if (nominal.tv_nsec >= 1000000000L) {
            nominal.tv_nsec -= 1000000000L;
            ++nominal.tv_sec;
        }
    }
    return 0;
}
"""


def check(library, mode):
    with tempfile.TemporaryDirectory(prefix="cec-hook-") as temporary:
        directory = Path(temporary)
        source, executable = directory / "probe.c", directory / "probe"
        source.write_text(PROBE)
        subprocess.run(["cc", "-O2", str(source), "-o", str(executable)], check=True)

        control, endpoint = directory / "control", directory / "phase.sock"
        control.write_bytes(struct.pack("<IHHII", 0x52545048, 1, 16, 1, 0))
        stop = threading.Event()
        responses = []
        errors = []
        phase_ns, generation = 15_000_000, 1

        def serve(listener):
            while not stop.is_set():
                try:
                    connection, _ = listener.accept()
                except TimeoutError:
                    continue
                with connection:
                    connection.settimeout(2)
                    try:
                        with connection.makefile("rb") as incoming:
                            request = incoming.read(32)
                        if request.rstrip(b"\0") != b"tracking":
                            raise ValueError(f"unexpected phase request {request!r}")
                        now = time.monotonic_ns()
                        target = now + (phase_ns - now) % PERIOD_NS
                        if target - now < 2_000_000:
                            target += PERIOD_NS
                        seconds, nanoseconds = divmod(target, 1_000_000_000)
                        responses.append(generation)
                        connection.sendall(struct.pack("<QQiIQ", seconds, nanoseconds, 0, generation, phase_ns))
                    except (OSError, ValueError) as error:
                        errors.append(error)
                        return

        with control.open("r+b") as region, mmap.mmap(region.fileno(), 16) as shared, socket.socket(socket.AF_UNIX) as listener:
            listener.bind(str(endpoint))
            listener.listen()
            listener.settimeout(0.1)
            worker = threading.Thread(target=serve, args=(listener,), daemon=True)
            worker.start()
            environment = dict(os.environ)
            for name in ("RTTC_BOUNDARY_SOCKET", "RTTC_BOUNDARY_SIGNAL", "RTTC_BOUNDARY_INITIAL"):
                environment.pop(name, None)
            environment.update(LD_PRELOAD=str(library.resolve()), TASK_NAME="tracking",
                               PHASE_CONTROL_PATH=str(control), PHASE_DAEMON_SOCKET=str(endpoint))
            with subprocess.Popen([executable], env=environment, stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, text=True) as process:
                try:
                    for index in range(5):
                        if index == 3:
                            phase_ns, generation = 35_000_000, 2
                            struct.pack_into("<I", shared, 8, generation)
                        process.stdin.write("x")
                        process.stdin.flush()
                        if not select.select([process.stdout], [], [], 3)[0]:
                            raise RuntimeError(f"sleep {index + 1} did not complete: {errors}")
                        observed = int(process.stdout.readline())
                        expected = 35_000 if mode == "event" and index >= 3 else 15_000
                        count = 2 if mode == "event" and index >= 3 else 1
                        if len(responses) != count or (observed - expected) % 100_000 >= 8_000:
                            raise AssertionError((index + 1, observed, expected, responses))
                        print(f"sleep={index + 1} remainder_us={observed} expected_us={expected} phase_queries={count}")
                    if process.wait(timeout=3):
                        raise RuntimeError("C probe failed")
                finally:
                    stop.set()
                    if process.poll() is None:
                        process.kill()
                    worker.join(timeout=3)
            if errors:
                raise RuntimeError(errors)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("startup", "event"))
    parser.add_argument("library", type=Path)
    arguments = parser.parse_args()
    check(arguments.library, arguments.mode)
