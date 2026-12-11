#!/usr/bin/env python3
"""Time commands with optional warmup; retain every run, including failures."""

import argparse
from contextlib import nullcontext
import json
import statistics
import subprocess
import time


def measure(command, output, repeat=1, warmup=0, stdout=None):
    if repeat < 1 or warmup < 0:
        raise ValueError("repeat must be positive and warmup must not be negative")
    if stdout is not None and (repeat != 1 or warmup != 0):
        raise ValueError("separate stdout requires one run without warmup")
    samples, codes = [], []
    with open(output, "wb") as log, (open(stdout, "wb") if stdout else nullcontext(None)) as captured:
        for index in range(warmup + repeat):
            if captured is None:
                log.write(f"\nRun {index + 1} ({'warmup' if index < warmup else 'measured'})\n".encode())
                log.flush()
            start = time.perf_counter()
            result = subprocess.run(command, stdout=captured if captured is not None else log, stderr=log if captured is not None else subprocess.STDOUT, check=False)
            elapsed = time.perf_counter() - start
            if index >= warmup:
                samples.append(elapsed)
                codes.append(result.returncode)
    return {
        "exit": next((code for code in codes if code), 0),
        "exit_codes": codes,
        "seconds": statistics.median(samples),
        "samples_seconds": samples,
        "min_seconds": min(samples),
        "max_seconds": max(samples),
        "stdev_seconds": statistics.stdev(samples) if len(samples) > 1 else 0,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repeat", type=int, default=1)
    parser.add_argument("--warmup", type=int, default=0)
    parser.add_argument("--out", required=True)
    parser.add_argument("--stdout", help="capture stdout separately (one run only)")
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if not command or args.repeat < 1 or args.warmup < 0 or (args.stdout and (args.repeat != 1 or args.warmup != 0)):
        parser.error("provide a command, positive repeat, and nonnegative warmup")
    print(json.dumps(measure(command, args.out, args.repeat, args.warmup, args.stdout)))
