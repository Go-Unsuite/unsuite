import pathlib
import sys
import tempfile
import unittest

from measure import measure


class MeasureTests(unittest.TestCase):
    def test_warmup_is_excluded_and_failures_are_retained(self):
        with tempfile.TemporaryDirectory() as root:
            log = pathlib.Path(root) / "output.txt"
            result = measure([sys.executable, "-c", "print('example'); raise SystemExit(3)"], log, repeat=3, warmup=1)
            self.assertEqual(result["exit_codes"], [3, 3, 3])
            self.assertEqual(result["exit"], 3)
            self.assertEqual(len(result["samples_seconds"]), 3)
            self.assertEqual(result["seconds"], sorted(result["samples_seconds"])[1])
            self.assertLessEqual(result["min_seconds"], result["seconds"])
            self.assertGreaterEqual(result["max_seconds"], result["seconds"])
            self.assertEqual(log.read_text().count("example"), 4)

    def test_invalid_repetitions(self):
        with self.assertRaises(ValueError):
            measure([], "unused", repeat=0)

    def test_separate_stdout_keeps_machine_readable_streams(self):
        with tempfile.TemporaryDirectory() as root:
            log, output = pathlib.Path(root) / "stderr", pathlib.Path(root) / "stdout"
            result = measure([sys.executable, "-c", "import sys; print('{}'); print('progress', file=sys.stderr)"], log, stdout=output)
            self.assertEqual(result["exit"], 0)
            self.assertEqual(output.read_text(), "{}\n")
            self.assertEqual(log.read_text(), "progress\n")


if __name__ == "__main__":
    unittest.main()
