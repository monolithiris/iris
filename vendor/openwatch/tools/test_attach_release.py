#!/usr/bin/env python3
"""Tests for tools/attach_release.py."""

from __future__ import annotations

import hashlib
import json
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import attach_release


class DecideTests(unittest.TestCase):
	def test_upload_when_missing(self):
		self.assertEqual(attach_release.decide_with_hash("abc", "a.zip", {}), "upload")

	def test_skip_same_hash(self):
		self.assertEqual(
			attach_release.decide_with_hash("abc", "a.zip", {"a.zip": "abc"}), "skip"
		)

	def test_conflict_different_hash(self):
		self.assertEqual(
			attach_release.decide_with_hash("abc", "a.zip", {"a.zip": "def"}),
			"conflict",
		)


class FakeGitea(BaseHTTPRequestHandler):
	assets: list[dict] = []
	uploads: list[str] = []
	upload_status: int = 201
	download_bodies: dict[str, bytes] = {}

	def log_message(self, format, *args):  # noqa: A003
		return

	def do_GET(self):  # noqa: N802
		if self.path.endswith("/assets") or "/releases/" in self.path and self.path.endswith(
			"/assets"
		):
			body = json.dumps(self.assets).encode()
			self.send_response(200)
			self.send_header("Content-Type", "application/json")
			self.send_header("Content-Length", str(len(body)))
			self.end_headers()
			self.wfile.write(body)
			return
		if "/releases/assets/" in self.path:
			aid = int(self.path.rsplit("/", 1)[-1])
			for a in self.assets:
				if a.get("id") == aid:
					data = self.download_bodies.get(a["name"], b"")
					self.send_response(200)
					self.send_header("Content-Length", str(len(data)))
					self.end_headers()
					self.wfile.write(data)
					return
			self.send_response(404)
			self.end_headers()
			return
		if self.path.startswith("/download/"):
			name = self.path.rsplit("/", 1)[-1]
			data = self.download_bodies.get(name, b"")
			self.send_response(200)
			self.send_header("Content-Length", str(len(data)))
			self.end_headers()
			self.wfile.write(data)
			return
		self.send_response(404)
		self.end_headers()

	def do_POST(self):  # noqa: N802
		length = int(self.headers.get("Content-Length", "0"))
		_ = self.rfile.read(length)
		# name= query
		name = "unknown"
		if "name=" in self.path:
			name = self.path.split("name=", 1)[1]
		FakeGitea.uploads.append(name)
		self.send_response(FakeGitea.upload_status)
		self.end_headers()


def _serve():
	httpd = HTTPServer(("127.0.0.1", 0), FakeGitea)
	t = threading.Thread(target=httpd.serve_forever, daemon=True)
	t.start()
	return httpd


class AttachHTTPTests(unittest.TestCase):
	def setUp(self):
		FakeGitea.assets = []
		FakeGitea.uploads = []
		FakeGitea.upload_status = 201
		FakeGitea.download_bodies = {}
		self.httpd = _serve()
		host, port = self.httpd.server_address
		self.base = f"http://{host}:{port}"
		self.tmp = tempfile.TemporaryDirectory()
		self.dir = Path(self.tmp.name)

	def tearDown(self):
		self.httpd.shutdown()
		self.tmp.cleanup()

	def _client(self):
		return attach_release.GiteaClient(self.base, "tok", "o", "r")

	def _file(self, name: str, data: bytes) -> Path:
		path = self.dir / name
		path.write_bytes(data)
		return path

	def test_missing_uploads(self):
		path = self._file("a.zip", b"hello")
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=False)
		self.assertEqual(code, 0)
		self.assertEqual(FakeGitea.uploads, ["a.zip"])

	def test_skip_same_hash(self):
		data = b"same-bytes"
		path = self._file("a.zip", data)
		digest = hashlib.sha256(data).hexdigest()
		FakeGitea.assets = [
			{
				"id": 9,
				"name": "a.zip",
				"browser_download_url": f"{self.base}/download/a.zip",
			}
		]
		FakeGitea.download_bodies["a.zip"] = data
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=False)
		self.assertEqual(code, 0)
		self.assertEqual(FakeGitea.uploads, [])
		self.assertEqual(digest, hashlib.sha256(data).hexdigest())

	def test_conflict_no_upload(self):
		path = self._file("a.zip", b"local")
		FakeGitea.assets = [
			{
				"id": 9,
				"name": "a.zip",
				"browser_download_url": f"{self.base}/download/a.zip",
			}
		]
		FakeGitea.download_bodies["a.zip"] = b"remote"
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=False)
		self.assertEqual(code, 1)
		self.assertEqual(FakeGitea.uploads, [])

	def test_upload_500(self):
		FakeGitea.upload_status = 500
		path = self._file("a.zip", b"x")
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=False)
		self.assertEqual(code, 1)
		self.assertEqual(FakeGitea.uploads, ["a.zip"])

	def test_dry_run_missing_no_upload(self):
		path = self._file("a.zip", b"x")
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=True)
		self.assertEqual(code, 0)
		self.assertEqual(FakeGitea.uploads, [])

	def test_dry_run_conflict(self):
		path = self._file("a.zip", b"local")
		FakeGitea.assets = [
			{
				"id": 9,
				"name": "a.zip",
				"browser_download_url": f"{self.base}/download/a.zip",
			}
		]
		FakeGitea.download_bodies["a.zip"] = b"remote"
		code = attach_release.attach_files(self._client(), 1, [path], dry_run=True)
		self.assertEqual(code, 1)
		self.assertEqual(FakeGitea.uploads, [])


if __name__ == "__main__":
	unittest.main()
