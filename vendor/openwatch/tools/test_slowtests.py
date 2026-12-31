"""Tests for the slow-test report, on go test -json lines made like the ones go 1.27 writes."""
import io
import json
import os
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest.mock import patch

import slowtests


def ev(sec, action, test=None, pkg="ow/a", **fields):
    """One go test -json line, sec seconds into the run."""
    line = {"Time": "2026-11-01T12:00:%09.6f-05:00" % sec, "Action": action, "Package": pkg, **fields}
    if test:
        line["Test"] = test
    return json.dumps(line)


PASSING = [
    ev(0, "start"), ev(0, "run", "TestSerial"), ev(1, "pass", "TestSerial", Elapsed=1.0),
    ev(1, "run", "TestPar"), ev(1, "pause", "TestPar"),
    ev(1, "run", "TestSubs"), ev(1, "run", "TestSubs/x"), ev(3, "pass", "TestSubs/x", Elapsed=2.0),
    ev(3, "run", "TestSubs/y"), ev(3, "pause", "TestSubs/y"), ev(3, "cont", "TestSubs/y"),
    ev(6, "pass", "TestSubs/y", Elapsed=3.0), ev(6, "pass", "TestSubs", Elapsed=5.0),
    ev(6, "run", "TestSkip"), ev(6, "skip", "TestSkip", Elapsed=0),
    ev(6, "cont", "TestPar"), ev(10, "pass", "TestPar", Elapsed=4.0), ev(10, "pass", Elapsed=10.1),
    ev(0, "start", pkg="ow/none"), ev(0, "output", pkg="ow/none", Output="?   \tow/none\t[no test files]\n"),
    ev(0, "skip", pkg="ow/none", Elapsed=0),
]


class ReportTests(unittest.TestCase):
    def test_subtests_fold_under_their_test_and_parallel_tests_are_marked(self):
        lines = slowtests.report(PASSING).splitlines()
        self.assertEqual(lines[2:7], [
            "     5.00  PASS         ow/a.TestSubs (subtests: 2)",
            "     3.00  PASS    par    /y",
            "     2.00  PASS           /x",
            "     4.00  PASS    par  ow/a.TestPar",
            "     1.00  PASS         ow/a.TestSerial",
        ])
        self.assertNotIn("ow/none", "\n".join(lines))  # no test files
        self.assertNotIn("still running", "\n".join(lines))
        self.assertEqual(lines[-2:], ["    10.10  PASS        4  ow/a",
                                      "    10.10  sum         4  first to last event: 10.00 s"])

    def test_filters(self):
        lines = PASSING + [ev(0, "run", "TestB", pkg="ow/b"), ev(9, "pass", "TestB", pkg="ow/b", Elapsed=9.0)]
        text = slowtests.report(lines, top=1, least=2.5, pkg="ow/a$")
        self.assertIn("ow/a.TestSubs (subtests: 2)\n     3.00  PASS    par    /y\npackages", text)  # /x is under 2.5 s
        self.assertNotIn("ow/b", text)

    def test_a_timeout_leaves_its_tests_running(self):
        lines = [ev(0, "start"), ev(0, "run", "TestPar"), ev(0, "pause", "TestPar"),
                 ev(0.5, "run", "TestHang"), ev(0.5, "run", "TestHang/deep"),
                 ev(2.5, "output", "TestHang/deep", Output="panic: test timed out after 2s\n"),
                 ev(2.5, "output", "TestHang/deep", Output="\trunning tests:\n"), ev(2.6, "fail", Elapsed=2.6)]
        tests, packages = slowtests.parse(lines)
        self.assertEqual(tests["ow/a", "TestHang/deep"]["result"], "RUNNING")
        self.assertAlmostEqual(tests["ow/a", "TestHang/deep"]["secs"], 2.1, places=3)
        self.assertEqual((tests["ow/a", "TestPar"]["result"], tests["ow/a", "TestPar"]["secs"]), ("PAUSED", 0.0))
        self.assertEqual((packages["ow/a"]["result"], packages["ow/a"]["note"]), ("FAIL", "timed out"))
        self.assertIn("still running when the events end (tests waiting in t.Parallel: 1):\n"
                      "     2.10  RUNNING      ow/a.TestHang\n     2.10  RUNNING      ow/a.TestHang/deep\n",
                      slowtests.report(lines))

    def test_a_parallel_test_that_hangs_after_it_continues_is_still_running(self):
        # The shape of a real go 1.27 hang: TestParHang works 0.1 s, waits in t.Parallel, goes on and hangs.
        lines = [ev(0, "start"), ev(0, "run", "TestSerial"), ev(0.5, "pass", "TestSerial", Elapsed=0.5),
                 ev(0.5, "run", "TestParHang"), ev(0.6, "pause", "TestParHang"),
                 ev(0.6, "run", "TestParOK"), ev(0.6, "pause", "TestParOK"),
                 ev(0.6, "cont", "TestParHang"), ev(0.6, "cont", "TestParOK"),
                 ev(2, "output", "TestParOK", Output="panic: test timed out after 2s\n"),
                 ev(2, "pass", "TestParOK", Elapsed=0.3), ev(2, "fail", Elapsed=2.0)]
        tests, _ = slowtests.parse(lines)
        self.assertAlmostEqual(tests["ow/a", "TestParHang"]["secs"], 1.5, places=3)  # 0.1 before the pause, 1.4 after
        self.assertIn("(tests waiting in t.Parallel: 0):\n     1.50  RUNNING par  ow/a.TestParHang\npackages",
                      slowtests.report(lines))

    def test_the_latest_panic_or_fatal_line_names_a_failed_package(self):
        printed = "panic: only printed text, the test passes\n"
        lines = [ev(0, "output", "TestPrints", pkg="ow/pass", Output=printed),
                 ev(0, "pass", "TestPrints", pkg="ow/pass", Elapsed=0), ev(0.1, "pass", pkg="ow/pass", Elapsed=0.1),
                 ev(0, "output", "TestPrints", pkg="ow/hang", Output=printed),
                 ev(2, "output", "TestHang", pkg="ow/hang", Output="panic: test timed out after 2s\n"),
                 ev(2, "fail", pkg="ow/hang", Elapsed=2.0),
                 ev(0, "output", "TestMapWrites", pkg="ow/maps", Output="fatal error: concurrent map writes\n"),
                 ev(0.1, "fail", pkg="ow/maps", Elapsed=0.1)]
        _, packages = slowtests.parse(lines)
        self.assertEqual({k: p["note"] for k, p in packages.items()},
                         {"ow/pass": "", "ow/hang": "timed out", "ow/maps": "fatal error"})

    def test_a_panic_and_a_build_failure_mark_their_packages(self):
        lines = [ev(0, "start"), ev(0, "run", "TestLong"), ev(0, "pause", "TestLong"), ev(0, "run", "TestBoom"),
                 ev(0.2, "output", "TestBoom", Output="--- FAIL: TestBoom (0.20s)\n"),
                 ev(0.2, "output", "TestBoom", Output="panic: boom [recovered, repanicked]\n"),
                 ev(0.2, "fail", "TestBoom", Elapsed=0.2), ev(0.2, "fail", Elapsed=0.217)]
        # ow/b and ow/c both import ow/lib, which does not build. Its message comes once, before their fails.
        lines += [json.dumps({"ImportPath": "ow/lib", "Action": "build-output", "Output": out})
                  for out in ("# ow/lib\n", "lib.go:5:2: undefined: x\n")]
        lines += [json.dumps({"ImportPath": "ow/lib", "Action": "build-fail"})]
        for pkg in ("ow/b", "ow/c"):
            lines += [ev(1, "start", pkg=pkg), ev(1, "fail", pkg=pkg, Elapsed=0, FailedBuild="ow/lib")]
        tests, packages = slowtests.parse(lines)
        self.assertEqual(tests["ow/a", "TestBoom"]["result"], "FAIL")
        self.assertEqual(tests["ow/a", "TestLong"]["result"], "PAUSED")
        self.assertEqual({k: p["note"] for k, p in packages.items()},
                         {"ow/a": "panic", "ow/b": "build failed", "ow/c": "build failed"})
        self.assertTrue(slowtests.report(lines).endswith(
            "first to last event: 1.00 s\nbuild output:\n# ow/lib\nlib.go:5:2: undefined: x"))

    def test_a_killed_run_is_read_up_to_its_cut_line(self):
        lines = ["not an event", ev(0, "start"), ev(1, "run", "TestA"), ev(4, "output", "TestA", Output="work\n"),
                 ev(5, "run", "TestB")[:30]]
        tests, packages = slowtests.parse(lines)
        self.assertEqual(list(tests), [("ow/a", "TestA")])
        self.assertEqual((tests["ow/a", "TestA"]["result"], tests["ow/a", "TestA"]["secs"]), ("RUNNING", 3.0))
        self.assertEqual((packages["ow/a"]["result"], packages["ow/a"]["secs"]), ("RUNNING", 4.0))


class MainTests(unittest.TestCase):
    def test_a_run_keeps_its_events_next_to_its_report_and_a_file_is_only_read(self):
        for goflags, want in (("-mod=mod", "-mod=mod -p=6"), ("-p=2", "-p=2")):
            def fake(args, stdout, env, cwd):
                self.assertEqual(args[2:], ["test", "-json", "-count=1", "-timeout", "5m", "./internal/fileutil/"])
                self.assertEqual(env["GOFLAGS"], want)
                stdout.write("\n".join(PASSING).encode())
                return subprocess.CompletedProcess(args, 1)
            with tempfile.TemporaryDirectory() as out, patch.dict(os.environ, {"GOFLAGS": goflags}), \
                    patch.object(slowtests.subprocess, "run", fake), redirect_stdout(io.StringIO()) as shown:
                self.assertEqual(slowtests.main(["./internal/fileutil/", "--timeout", "5m", "--out", out]), 1)
                names = sorted(os.listdir(out))
                self.assertEqual([os.path.splitext(n)[1] for n in names], [".jsonl", ".txt"])
                self.assertEqual(os.path.splitext(names[0])[0], os.path.splitext(names[1])[0])
                with open(os.path.join(out, names[1]), encoding="utf-8") as fh:
                    self.assertIn("ow/a.TestSubs", fh.read())
                self.assertEqual(slowtests.main([os.path.join(out, names[0])]), 0)
                self.assertEqual(len(os.listdir(out)), 2)
                self.assertEqual(shown.getvalue().count("ow/a.TestSubs"), 2)

    def test_a_run_stopped_by_hand_reports_what_was_running(self):
        def fake(args, stdout, env, cwd):
            stdout.write("\n".join(PASSING[:7]).encode())  # up to TestSubs/x's run
            raise KeyboardInterrupt
        with tempfile.TemporaryDirectory() as out, patch.object(slowtests.subprocess, "run", fake), \
                redirect_stdout(io.StringIO()) as shown:
            self.assertEqual(slowtests.main(["./x/", "--out", out]), 130)
        self.assertIn("(tests waiting in t.Parallel: 1):\n     0.00  RUNNING      ow/a.TestSubs\n", shown.getvalue())

    def test_a_run_stopped_before_go_wrote_an_event_says_so(self):
        def fake(args, stdout, env, cwd):
            raise KeyboardInterrupt  # still in go.py's wait for free memory
        with tempfile.TemporaryDirectory() as out, patch.object(slowtests.subprocess, "run", fake), \
                redirect_stdout(io.StringIO()) as shown:
            self.assertEqual(slowtests.main(["./x/", "--out", out]), 130)
        self.assertIn("no go test -json events in ", shown.getvalue())

    def test_a_saved_file_with_a_byte_order_mark_loses_no_event(self):
        # utf-8-sig: Out-File -Encoding utf8. utf-16: Windows PowerShell 5.1's plain > and Out-File.
        for encoding in ("utf-8-sig", "utf-16"):
            with tempfile.TemporaryDirectory() as out:
                path = os.path.join(out, "events.jsonl")
                with open(path, "w", encoding=encoding, newline="\r\n") as fh:
                    fh.write(PASSING[1] + "\n" + ev(4, "output", "TestSerial", Output="work\n") + "\n")
                with redirect_stdout(io.StringIO()) as shown:
                    self.assertEqual(slowtests.main([path]), 0)
            # TestSerial's run, right after the mark, starts its 4 s.
            self.assertIn("     4.00  RUNNING      ow/a.TestSerial", shown.getvalue(), encoding)

    def test_stdin_with_a_byte_order_mark_loses_no_event(self):
        data = b"\xef\xbb\xbf" + (PASSING[1] + "\n" + ev(4, "output", "TestSerial", Output="work\n")).encode()
        with patch.object(slowtests.sys, "stdin", io.TextIOWrapper(io.BytesIO(data), encoding="utf-8")), \
                redirect_stdout(io.StringIO()) as shown:
            self.assertEqual(slowtests.main(["-"]), 0)
        self.assertIn("     4.00  RUNNING      ow/a.TestSerial", shown.getvalue())

    def test_a_file_with_no_event_says_so(self):
        with tempfile.TemporaryDirectory() as out:
            path = os.path.join(out, "notes.txt")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("not go test output\n")
            with redirect_stdout(io.StringIO()) as shown:
                self.assertEqual(slowtests.main([path]), 1)
        self.assertEqual(shown.getvalue(), "no go test -json events in %s\n" % path)

    def test_a_missing_jsonl_file_is_not_tested_as_a_package(self):
        with tempfile.TemporaryDirectory() as out, \
                patch.object(slowtests.subprocess, "run", side_effect=AssertionError("go test ran")):
            with self.assertRaises(FileNotFoundError):
                slowtests.main([os.path.join(out, "nope.jsonl"), "--out", out])
            self.assertEqual(os.listdir(out), [])


if __name__ == "__main__":
    unittest.main()
