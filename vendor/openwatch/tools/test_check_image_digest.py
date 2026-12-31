#!/usr/bin/env python3
"""Tests for tools/check_image_digest.py."""

from __future__ import annotations

import unittest
from unittest import mock

import check_image_digest


class MatchTests(unittest.TestCase):
	def test_container_image_identity(self):
		with mock.patch.object(check_image_digest.subprocess, "check_output",
			side_effect=["sha256:abc", '["registry.example/org/image@sha256:def"]']) as read:
			self.assertEqual(check_image_digest.inspect_repo_digests("live"), ["registry.example/org/image@sha256:def"])
		self.assertEqual(read.call_args_list[0].args[0], ["docker", "container", "inspect", "--format", "{{.Image}}", "live"])
		self.assertEqual(read.call_args_list[1].args[0], ["docker", "image", "inspect", "--format", "{{json .RepoDigests}}", "sha256:abc"])

	def test_host_input(self):
		with mock.patch.object(check_image_digest, "inspect_repo_digests", return_value=["example.org:5000/openwatch/openwatch@sha256:abc"]), mock.patch.object(check_image_digest.image_tags_match, "RegistryClient") as registry:
			registry.return_value.manifest_digest.return_value = "sha256:abc"
			self.assertEqual(check_image_digest.main(["--tag", "v1", "--host", "https://example.org:5000/"]), 0)
			self.assertEqual(registry.call_args.args[0], "example.org:5000")
			for host in ["", "http://example.org", "example.org/path", "example.org:bad"]:
				with self.assertRaises(SystemExit), mock.patch("sys.stderr"):
					check_image_digest.main(["--tag", "v1", "--host", host])

	def test_match(self):
		digests = ["registry.example/openwatch/openwatch@sha256:abc"]
		self.assertTrue(
			check_image_digest.container_matches_tag(
				digests, "sha256:abc", "openwatch/openwatch"
			)
		)

	def test_mismatch(self):
		digests = ["registry.example/openwatch/openwatch@sha256:abc"]
		self.assertFalse(
			check_image_digest.container_matches_tag(
				digests, "sha256:def", "openwatch/openwatch"
			)
		)

	def test_wrong_repository_does_not_match(self):
		digests = ["registry.example/other/repo@sha256:abc"]
		self.assertFalse(
			check_image_digest.container_matches_tag(
				digests, "sha256:abc", "openwatch/openwatch"
			)
		)

	def test_empty(self):
		self.assertFalse(
			check_image_digest.container_matches_tag(
				[], "sha256:abc", "openwatch/openwatch"
			)
		)

	def test_wrong_host_does_not_match(self):
		digests = ["other.example/openwatch/openwatch@sha256:abc"]
		self.assertFalse(
			check_image_digest.container_matches_tag(
				digests, "sha256:abc", "openwatch/openwatch", host="registry.example"
			)
		)
		self.assertTrue(
			check_image_digest.container_matches_tag(
				digests, "sha256:abc", "openwatch/openwatch", host="https://other.example/"
			)
		)

	def test_parse(self):
		self.assertEqual(
			check_image_digest.digest_from_repo_digest(
				"registry.example/openwatch/openwatch@sha256:abc"
			),
			"sha256:abc",
		)


if __name__ == "__main__":
	unittest.main()
