#!/usr/bin/env python3
"""Fill an empty Gitea Release body from commit subjects since the previous SemVer tag."""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

HTTP_TIMEOUT = 30
_LOOPBACK_HOSTS = {"127.0.0.1", "localhost", "::1"}


def _validate_http_url(url: str) -> urllib.parse.ParseResult:
	parsed = urllib.parse.urlparse(url)
	if parsed.scheme == "https" and parsed.hostname:
		return parsed
	if parsed.scheme == "http" and (parsed.hostname or "").lower() in _LOOPBACK_HOSTS:
		return parsed
	raise SystemExit(f"refusing non-HTTPS URL: {url!r}")


class _SafeRedirectHandler(urllib.request.HTTPRedirectHandler):
	def __init__(self, allowed_origin: tuple[str, str]) -> None:
		self._allowed_origin = allowed_origin

	def redirect_request(self, req, fp, code, msg, headers, newurl):
		target = urllib.parse.urljoin(req.full_url, newurl)
		parsed = _validate_http_url(target)
		origin = (parsed.scheme.lower(), parsed.netloc.lower())
		if self._allowed_origin[0] == "https" and origin[0] != "https":
			raise SystemExit(f"refusing HTTPS downgrade redirect to {target!r}")
		new_req = super().redirect_request(req, fp, code, msg, headers, target)
		if new_req is not None and origin != self._allowed_origin:
			new_req.remove_header("Authorization")
			new_req.unredirected_hdrs.pop("Authorization", None)
		return new_req

SEMVER_RE = re.compile(
	r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
	r"(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$"
)


def normalize_tag(raw: str) -> str:
	ver = raw[1:] if raw.startswith("v") else raw
	if not SEMVER_RE.match(ver):
		raise SystemExit(f"tag must be SemVer with optional leading v (got {raw})")
	return f"v{ver}"


def parse_semver(tag: str) -> tuple:
	ver = tag[1:] if tag.startswith("v") else tag
	m = SEMVER_RE.match(ver)
	if not m:
		raise ValueError(tag)
	major, minor, patch = int(m.group(1)), int(m.group(2)), int(m.group(3))
	pre = m.group(4) or ""
	# Empty pre-release sorts after any pre-release (SemVer).
	pre_key = (0, pre) if pre else (1, "")
	return (major, minor, patch, pre_key)


def body_is_empty(body: str | None) -> bool:
	return body is None or body.strip() == ""


def git_output(*args: str) -> str:
	return subprocess.check_output(["git", *args], text=True).strip()


def list_semver_ancestor_tags(tag: str) -> list[str]:
	out = git_output("tag", "--list", "--merged", tag)
	tags = []
	for line in out.splitlines():
		t = line.strip()
		if not t:
			continue
		ver = t[1:] if t.startswith("v") else t
		if SEMVER_RE.match(ver):
			tags.append(normalize_tag(t))
	return tags


def previous_semver_tag(tag: str) -> str | None:
	tag = normalize_tag(tag)
	cands = [t for t in list_semver_ancestor_tags(tag) if t != tag]
	if not cands:
		return None
	return max(cands, key=parse_semver)


def commit_subjects(tag: str, previous: str | None) -> list[str]:
	tag = normalize_tag(tag)
	if previous:
		rng = f"{previous}..{tag}"
	else:
		rng = tag
	out = git_output("log", "--format=%s", rng)
	if not out:
		return []
	return out.splitlines()


def format_notes(tag: str, previous: str | None, subjects: list[str]) -> str:
	prev = previous or "(root)"
	lines = [f"## {prev} → {tag}", ""]
	lines.extend(subjects)
	return "\n".join(lines).rstrip() + "\n"


class GiteaClient:
	def __init__(self, base: str, token: str, owner: str, repo: str) -> None:
		self.base = base.rstrip("/")
		parsed = _validate_http_url(self.base)
		self._origin = (parsed.scheme.lower(), parsed.netloc.lower())
		self._opener = urllib.request.build_opener(_SafeRedirectHandler(self._origin))
		self.token = token
		self.owner = owner
		self.repo = repo
		self.patches = 0

	def _req(
		self, method: str, path: str, data: bytes | None = None
	) -> tuple[int, bytes]:
		url = f"{self.base}{path}"
		_validate_http_url(url)
		hdrs = {
			"Authorization": f"token {self.token}",
			"User-Agent": "OpenWatch-release_notes/1.0",
		}
		if data is not None:
			hdrs["Content-Type"] = "application/json"
		req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
		try:
			with self._opener.open(req, timeout=HTTP_TIMEOUT) as resp:
				return int(resp.status), resp.read()
		except urllib.error.HTTPError as e:
			return int(e.code), e.read()

	def get_release(self, release_id: int) -> dict[str, Any]:
		code, body = self._req(
			"GET", f"/api/v1/repos/{self.owner}/{self.repo}/releases/{release_id}"
		)
		if code != 200:
			raise SystemExit(f"get release HTTP {code}: {body[:500]!r}")
		return json.loads(body.decode())

	def patch_body(self, release_id: int, body: str) -> int:
		payload = json.dumps({"body": body}).encode()
		code, resp = self._req(
			"PATCH",
			f"/api/v1/repos/{self.owner}/{self.repo}/releases/{release_id}",
			data=payload,
		)
		self.patches += 1
		if code not in (200, 201):
			sys.stderr.write(f"PATCH release HTTP {code}: {resp[:500]!r}\n")
		return code


def publish_notes(
	client: GiteaClient, release_id: int, tag: str, text: str
) -> int:
	rel = client.get_release(release_id)
	if not body_is_empty(rel.get("body")):
		print("body already set; no PATCH")
		return 0
	code = client.patch_body(release_id, text)
	return 0 if code in (200, 201) else 1


def main(argv: list[str] | None = None) -> int:
	p = argparse.ArgumentParser(description=__doc__)
	p.add_argument("tag", help="SemVer tag for this release (e.g. v0.0.7)")
	p.add_argument("--publish", action="store_true")
	p.add_argument("--release-id", type=int)
	p.add_argument(
		"--server",
		default=os.environ.get("GITHUB_SERVER_URL")
		or os.environ.get("GITEA_SERVER_URL")
		or "",
	)
	repo_env = os.environ.get("GITHUB_REPOSITORY", "/")
	p.add_argument("--owner", default=repo_env.split("/")[0])
	p.add_argument("--repo", default=repo_env.split("/")[-1])
	p.add_argument(
		"--token",
		default=os.environ.get("GITEA_TOKEN") or os.environ.get("GITHUB_TOKEN") or "",
	)
	args = p.parse_args(argv)
	tag = normalize_tag(args.tag)
	prev = previous_semver_tag(tag)
	subjects = commit_subjects(tag, prev)
	text = format_notes(tag, prev, subjects)
	if not args.publish:
		sys.stdout.write(text)
		return 0
	if args.release_id is None:
		sys.stderr.write("--publish needs --release-id\n")
		return 2
	if not args.server or not args.token or not args.owner or not args.repo:
		sys.stderr.write("need server/token/owner/repo for --publish\n")
		return 2
	client = GiteaClient(args.server, args.token, args.owner, args.repo)
	return publish_notes(client, args.release_id, tag, text)


if __name__ == "__main__":
	raise SystemExit(main())
