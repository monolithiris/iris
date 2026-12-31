"""The gate's split of the largest test package: python -m unittest tools/test_gate.py"""
import contextlib
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import gate  # noqa: E402


class Split(unittest.TestCase):
    def test_every_name_is_in_one_group(self):
        ends = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_\u00e9"
        for n, groups in gate.SPLIT_GROUPS.items():
            self.assertEqual(len(groups), n if n > 1 else 0)
            for end in ends if groups else "":
                self.assertEqual(sum(bool(re.search(g, "TestName" + end)) for g in groups), 1, (n, end))

    def test_a_small_computer_runs_one_process_under_the_old_cap(self):
        for cpus, free in ((4, 6), (32, 12), (4, 60), (8, 15), (1, 4)):
            self.assertEqual(gate.split_for(cpus, free), (1, 8), (cpus, free))

    def test_the_cap_leaves_memory_free(self):
        for cpus in (1, 4, 8, 16, 32, 64):
            for free in range(9, 129):
                split, cap = gate.split_for(cpus, free)
                self.assertIn(split, gate.SPLIT_GROUPS)
                self.assertTrue(split == 1 or free - cap >= 8, (cpus, free))


class Outcome(unittest.TestCase):
    """test_checks on what go test printed: (action, test, output) lines of one package."""

    def problems(self, events, code, stderr="", quarantine=()):
        lines = [json.dumps({"Package": "p", "Action": a, **({"Test": t} if t else {}), **({"Output": o} if o else {})})
                 for a, t, o in events]
        done = subprocess.CompletedProcess([], code, "\n".join(lines), stderr)
        with tempfile.TemporaryDirectory() as place, \
                mock.patch.object(gate, "run_all_tests", return_value=done), \
                mock.patch.object(gate, "git_dir", return_value=place), \
                mock.patch.object(gate, "load_quarantine", return_value=None), \
                mock.patch.object(gate, "quarantine_issue", side_effect=lambda name, _: "1" if name in quarantine else None), \
                contextlib.redirect_stdout(io.StringIO()):
            return gate.test_checks(place, {}, 1)[0]

    def test_a_clean_run_passes(self):
        self.assertEqual(self.problems([("run", "A", ""), ("pass", "A", ""), ("pass", "", "")], 0), [])

    def test_a_killed_run_fails(self):
        self.assertTrue(self.problems([("run", "A", ""), ("pass", "A", "")], 1, "signal: killed"))
        self.assertTrue(self.problems([("run", "A", "")], 1))

    def test_a_quarantined_failure_is_allowed_but_hides_no_death(self):
        failed = [("run", "A", ""), ("fail", "A", ""), ("fail", "", "")]
        self.assertEqual(self.problems(failed, 1, quarantine=("p.A",)), [])
        self.assertTrue(self.problems([("run", "B", "")] + failed, 1, quarantine=("p.A",)))
        self.assertTrue(self.problems([("output", "A", "panic: boom\n")] + failed, 1, quarantine=("p.A",)))
        self.assertTrue(self.problems(failed, 1, "go test ran past 9 s " + gate.WAS_STOPPED, quarantine=("p.A",)))
        # go killed after the test failed and before its package ended
        self.assertTrue(self.problems(failed[:2], 1, "signal: killed", quarantine=("p.A",)))
        # the test's process killed after its last test, and go killed in a later package
        killed = failed[:2] + [("output", "", "signal: killed\n")] + failed[2:]
        self.assertTrue(self.problems(killed, 1, quarantine=("p.A",)))
        self.assertTrue(self.problems([("start", "", "")] + failed + [("start", "", "")], 1, quarantine=("p.A",)))
        self.assertEqual(self.problems([("start", "", "")] + failed, 1, quarantine=("p.A",)), [])

    def test_a_passing_test_that_prints_a_panic_is_no_death(self):
        printed = [("run", "B", ""), ("output", "B", "panic: expected\n"), ("pass", "B", "")]
        failed = [("run", "A", ""), ("fail", "A", ""), ("fail", "", "")]
        self.assertEqual(self.problems(printed + failed, 1, quarantine=("p.A",)), [])
        # a goroutine it left behind panics after its PASS line: go lists that under it, before its pass
        left = [("run", "B", ""), ("output", "B", "--- PASS: B (0.00s)\n"), ("output", "B", "panic: boom\n"), ("pass", "B", "")]
        self.assertTrue(self.problems([("run", "A", ""), ("fail", "A", "")] + left + [("fail", "", "")], 1, quarantine=("p.A",)))


if __name__ == "__main__":
    unittest.main()
