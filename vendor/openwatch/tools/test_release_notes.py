#!/usr/bin/env python3
"""Tests for tools/release_notes.py."""

from __future__ import annotations

import json
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import release_notes


class BodyEmptyTests(unittest.TestCase):
	def test_none_and_whitespace(self):
		self.assertTrue(release_notes.body_is_empty(None))
		self.assertTrue(release_notes.body_is_empty(""))
		self.assertTrue(release_notes.body_is_empty("  \n"))
		self.assertFalse(release_notes.body_is_empty("hello"))


class SemverOrderTests(unittest.TestCase):
	def test_pre_before_release(self):
		self.assertLess(
			release_notes.parse_semver("v1.0.0-alpha.1"),
			release_notes.parse_semver("v1.0.0"),
		)

	def test_alpha_order(self):
		self.assertLess(
			release_notes.parse_semver("v1.0.1-alpha.1"),
			release_notes.parse_semver("v1.0.1-alpha.2"),
		)


class GitNotesTests(unittest.TestCase):
	def setUp(self):
		self.tmp = tempfile.TemporaryDirectory()
		self.root = Path(self.tmp.name)
		subprocess.check_call(["git", "init"], cwd=self.root)
		subprocess.check_call(
			["git", "config", "user.email", "t@example.com"], cwd=self.root
		)
		subprocess.check_call(
			["git", "config", "user.name", "t"], cwd=self.root
		)
		self._commit("root")
		subprocess.check_call(["git", "tag", "v1.0.0"], cwd=self.root)
		self._commit("feat: one")
		subprocess.check_call(["git", "tag", "not-semver"], cwd=self.root)
		self._commit("fix: two")
		subprocess.check_call(["git", "tag", "v1.1.0"], cwd=self.root)
		self._cwd = Path.cwd()
		# release_notes runs git in cwd
		import os

		os.chdir(self.root)

	def tearDown(self):
		import os

		os.chdir(self._cwd)
		self.tmp.cleanup()

	def _commit(self, msg: str):
		f = self.root / "f.txt"
		f.write_text(f.read_text() + msg + "\n" if f.exists() else msg + "\n")
		subprocess.check_call(["git", "add", "f.txt"], cwd=self.root)
		subprocess.check_call(["git", "commit", "-m", msg], cwd=self.root)

	def test_subjects_between_tags(self):
		prev = release_notes.previous_semver_tag("v1.1.0")
		self.assertEqual(prev, "v1.0.0")
		subs = release_notes.commit_subjects("v1.1.0", prev)
		self.assertEqual(subs, ["fix: two", "feat: one"])

	def test_ignores_non_semver_tag(self):
		prev = release_notes.previous_semver_tag("v1.1.0")
		self.assertEqual(prev, "v1.0.0")


class FakeRelease(BaseHTTPRequestHandler):
	body: str | None = ""
	patches: list[str] = []
	patch_status: int = 200

	def log_message(self, format, *args):  # noqa: A003
		return

	def do_GET(self):  # noqa: N802
		payload = json.dumps({"id": 1, "body": self.body}).encode()
		self.send_response(200)
		self.send_header("Content-Type", "application/json")
		self.send_header("Content-Length", str(len(payload)))
		self.end_headers()
		self.wfile.write(payload)

	def do_PATCH(self):  # noqa: N802
		n = int(self.headers.get("Content-Length", "0"))
		raw = self.rfile.read(n)
		FakeRelease.patches.append(raw.decode())
		self.send_response(FakeRelease.patch_status)
		self.end_headers()


class PublishHTTPTests(unittest.TestCase):
	def setUp(self):
		FakeRelease.body = ""
		FakeRelease.patches = []
		FakeRelease.patch_status = 200
		self.httpd = HTTPServer(("127.0.0.1", 0), FakeRelease)
		threading.Thread(target=self.httpd.serve_forever, daemon=True).start()
		host, port = self.httpd.server_address
		self.base = f"http://{host}:{port}"

	def tearDown(self):
		self.httpd.shutdown()

	def test_empty_body_patches(self):
		FakeRelease.body = ""
		client = release_notes.GiteaClient(self.base, "t", "o", "r")
		code = release_notes.publish_notes(client, 1, "v1.0.0", "notes\n")
		self.assertEqual(code, 0)
		self.assertEqual(len(FakeRelease.patches), 1)
		self.assertIn("notes", FakeRelease.patches[0])

	def test_whitespace_body_patches(self):
		FakeRelease.body = "  \n"
		client = release_notes.GiteaClient(self.base, "t", "o", "r")
		code = release_notes.publish_notes(client, 1, "v1.0.0", "notes\n")
		self.assertEqual(code, 0)
		self.assertEqual(len(FakeRelease.patches), 1)

	def test_written_body_skips(self):
		FakeRelease.body = "hello"
		client = release_notes.GiteaClient(self.base, "t", "o", "r")
		code = release_notes.publish_notes(client, 1, "v1.0.0", "notes\n")
		self.assertEqual(code, 0)
		self.assertEqual(FakeRelease.patches, [])

	def test_patch_500(self):
		FakeRelease.body = ""
		FakeRelease.patch_status = 500
		client = release_notes.GiteaClient(self.base, "t", "o", "r")
		code = release_notes.publish_notes(client, 1, "v1.0.0", "notes\n")
		self.assertEqual(code, 1)


if __name__ == "__main__":
	unittest.main()
