#!/usr/bin/env python3
"""Tests for tools/image_tags_match.py."""

from __future__ import annotations

import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

import image_tags_match


class DigestHelperTests(unittest.TestCase):
	def test_header_wins(self):
		d = image_tags_match.digest_from_headers_or_body(
			{"Docker-Content-Digest": "sha256:abc"}, b"body"
		)
		self.assertEqual(d, "sha256:abc")

	def test_body_hash_fallback(self):
		d = image_tags_match.digest_from_headers_or_body({}, b"abc")
		self.assertTrue(d.startswith("sha256:"))

	def test_match(self):
		self.assertTrue(image_tags_match.digests_match(["sha256:a", "sha256:a"]))
		self.assertFalse(image_tags_match.digests_match(["sha256:a", "sha256:b"]))


class FakeRegistry(BaseHTTPRequestHandler):
	# ref -> (digest_header or None, body)
	manifests: dict[str, tuple[str | None, bytes]] = {}
	token_ok = True
	saw_basic = False

	def log_message(self, format, *args):  # noqa: A003
		return

	def do_GET(self):  # noqa: N802
		if self.path.startswith("/token"):
			FakeRegistry.saw_basic = self.headers.get("Authorization", "").startswith(
				"Basic "
			)
			body = json.dumps({"token": "t"}).encode()
			self.send_response(200)
			self.send_header("Content-Length", str(len(body)))
			self.end_headers()
			self.wfile.write(body)
			return
		if "/manifests/" in self.path:
			ref = self.path.rsplit("/", 1)[-1]
			if ref not in FakeRegistry.manifests:
				self.send_response(404)
				self.end_headers()
				return
			digest, body = FakeRegistry.manifests[ref]
			self.send_response(200)
			if digest:
				self.send_header("Docker-Content-Digest", digest)
			self.send_header("Content-Length", str(len(body)))
			self.end_headers()
			self.wfile.write(body)
			return
		self.send_response(404)
		self.end_headers()


class RegistryClientTests(unittest.TestCase):
	def setUp(self):
		FakeRegistry.manifests = {
			"v1.0.0": ("sha256:aaa", b"m1"),
			"sha-dead": ("sha256:aaa", b"m1"),
			"latest": ("sha256:aaa", b"m1"),
			"main": ("sha256:aaa", b"m1"),
		}
		FakeRegistry.saw_basic = False
		self.httpd = HTTPServer(("127.0.0.1", 0), FakeRegistry)
		threading.Thread(target=self.httpd.serve_forever, daemon=True).start()
		host, port = self.httpd.server_address
		self.hostport = f"{host}:{port}"

	def tearDown(self):
		self.httpd.shutdown()

	def test_equal_mutable(self):
		# Point client at http by monkeypatching URL builder via host that we control:
		# RegistryClient uses https:// — for unit test call digest_from_headers path
		# through a thin local override.
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			# rewrite https to http for local server
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		d1 = c.manifest_digest("openwatch/openwatch", "v1.0.0")
		d2 = c.manifest_digest("openwatch/openwatch", "latest")
		self.assertEqual(d1, d2)
		self.assertEqual(d1, "sha256:aaa")

	def test_latest_mismatch_mutable(self):
		FakeRegistry.manifests["latest"] = ("sha256:bbb", b"m2")
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		refs = ["v1.0.0", "sha-dead", "latest", "main"]
		digests = [c.manifest_digest("openwatch/openwatch", r) for r in refs]
		self.assertFalse(image_tags_match.digests_match(digests))

	def test_without_mutable_ignores_latest_diff(self):
		FakeRegistry.manifests["latest"] = ("sha256:bbb", b"m2")
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		digests = [
			c.manifest_digest("openwatch/openwatch", "v1.0.0"),
			c.manifest_digest("openwatch/openwatch", "sha-dead"),
		]
		self.assertTrue(image_tags_match.digests_match(digests))

	def test_404(self):
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		with self.assertRaises(SystemExit):
			c.manifest_digest("openwatch/openwatch", "missing")

	def test_body_hash_when_no_header(self):
		FakeRegistry.manifests["v1.0.0"] = (None, b"same")
		FakeRegistry.manifests["sha-dead"] = (None, b"same")
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		d1 = c.manifest_digest("openwatch/openwatch", "v1.0.0")
		d2 = c.manifest_digest("openwatch/openwatch", "sha-dead")
		self.assertEqual(d1, d2)

	def test_body_hash_diff(self):
		FakeRegistry.manifests["v1.0.0"] = (None, b"a")
		FakeRegistry.manifests["sha-dead"] = (None, b"b")
		c = image_tags_match.RegistryClient(self.hostport, "u", "p")

		def raw(url, headers):
			url = url.replace("https://", "http://")
			return image_tags_match.RegistryClient._raw(c, url, headers)

		c._raw = raw  # type: ignore[method-assign]
		d1 = c.manifest_digest("openwatch/openwatch", "v1.0.0")
		d2 = c.manifest_digest("openwatch/openwatch", "sha-dead")
		self.assertNotEqual(d1, d2)


if __name__ == "__main__":
	unittest.main()
