import json
import tempfile
import unittest
from pathlib import Path

from compare_agent_requests import compare, read, summary


def point(**changes):
    return dict(dict(case="e1-500-middle", ms=10, ok=True, calls=1, auxiliary_calls=0,
                     input_tokens=1200, output_tokens=40, cached_tokens=20,
                     reasoning_tokens=8), **changes)


class ComparisonTests(unittest.TestCase):
    def load(self, *rows):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp) / "run.jsonl"
            p.write_text("\n".join(map(json.dumps, rows)), encoding="utf-8")
            return read(p)

    def test_percentile_and_subcounts(self):
        s = summary([point(ms=i) for i in range(1, 21)])
        self.assertEqual((s["p50_ms"], s["p95_ms"]), (10.5, 19))
        self.assertEqual((s["tokens"], s["cached_tokens"], s["reasoning_tokens"]),
                         (24800, 400, 160))

    def test_per_case_regression_is_not_hidden_by_improvement(self):
        result = compare(self.load(point(case="a"), point(case="b", ok=False)),
                         self.load(point(case="b"), point(case="a", ok=False)))
        self.assertEqual(result["improved"], ["b"])
        self.assertEqual(result["regressed"], ["a"])
        self.assertEqual(result["failed"], ["a"])

    def test_missing_sample_or_mismatched_repetitions(self):
        with self.assertRaises(ValueError):
            self.load()
        for other in (self.load(point(case="other")), self.load(point(), point())):
            with self.assertRaises(ValueError):
                compare(self.load(point()), other)

    def test_rejects_content_and_inconsistent_metadata_without_echo(self):
        for row in (point(text="SENSITIVE"), point(case="SENSITIVE!"), point(ms=float("nan")),
                    point(ok=1), point(calls=-1), point(cached_tokens=1201),
                    point(reasoning_tokens=41), point(ms=False), "SENSITIVE"):
            with self.assertRaises(ValueError) as raised:
                self.load(row)
            self.assertNotIn("SENSITIVE", str(raised.exception))


if __name__ == "__main__":
    unittest.main()
