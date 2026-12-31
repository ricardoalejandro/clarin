"""Compare two QA runs locally. Input is numerical JSONL, never a chat transcript."""

import argparse
import json
import math
import re
import statistics
import sys
from pathlib import Path

COUNTERS = (
    "calls", "auxiliary_calls", "input_tokens", "cached_tokens",
    "output_tokens", "reasoning_tokens",
)
FIELDS = {"case", "ok", "ms", *COUNTERS}


def read(path):
    cases = {}
    with path.open(encoding="utf-8") as rows:
        for n, row in enumerate(rows, 1):
            if not row.strip():
                continue
            try:
                record = json.loads(row)
                if not isinstance(record, dict) or set(record) != FIELDS:
                    raise ValueError()
                case = record["case"]
                if not isinstance(case, str) or not re.fullmatch(r"[a-z][a-z0-9_-]{0,63}", case):
                    raise ValueError()
                if type(record["ok"]) is not bool:
                    raise ValueError()
                if any(type(record[k]) is not int or record[k] < 0 for k in COUNTERS):
                    raise ValueError()
                if (type(record["ms"]) not in (float, int)
                        or not math.isfinite(record["ms"]) or record["ms"] < 0):
                    raise ValueError()
                if (record["cached_tokens"] > record["input_tokens"]
                        or record["reasoning_tokens"] > record["output_tokens"]):
                    raise ValueError()
            except (ValueError, OverflowError) as err:
                # Never echo untrusted input, including a malformed row.
                raise ValueError(f"Formato o métricas no válidas en la línea {n}.") from err
            cases.setdefault(case, []).append(record)
    if not cases:
        raise ValueError("La muestra está vacía.")
    return cases


def summary(rows):
    times = sorted(r["ms"] for r in rows)
    totals = {k: sum(r[k] for r in rows) for k in COUNTERS}
    return dict(
        n=len(rows),
        passed=sum(r["ok"] for r in rows),
        p50_ms=statistics.median(times),
        p95_ms=times[math.ceil(len(times) * .95) - 1],
        tokens=totals["input_tokens"] + totals["output_tokens"],
        **totals,
    )


def compare(before, after):
    if {k: len(v) for k, v in before.items()} != {k: len(v) for k, v in after.items()}:
        raise ValueError("Las revisiones deben cubrir los mismos casos y repeticiones.")
    cases = {}
    for name in sorted(before):
        base = summary(before[name])
        current = summary(after[name])
        cases[name] = dict(base=base, current=current,
                           gained=current["passed"] - base["passed"])
    return dict(
        base=summary([r for rows in before.values() for r in rows]),
        current=summary([r for rows in after.values() for r in rows]),
        improved=[name for name, case in cases.items() if case["gained"] > 0],
        regressed=[name for name, case in cases.items() if case["gained"] < 0],
        failed=[name for name, case in cases.items()
                if case["current"]["passed"] < case["current"]["n"]],
        cases=cases,
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base", type=Path)
    parser.add_argument("current", type=Path)
    args = parser.parse_args()
    try:
        result = compare(read(args.base), read(args.current))
    except OSError:
        parser.error("No se pudo abrir la muestra.")
    except UnicodeError:
        parser.error("La muestra debe estar en UTF-8.")
    except ValueError as err:
        parser.error(str(err))
    json.dump(result, sys.stdout, indent=2)
    print()
    return int(bool(result["failed"]))


if __name__ == "__main__":
    sys.exit(main())
