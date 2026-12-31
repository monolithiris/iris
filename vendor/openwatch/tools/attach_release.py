#!/usr/bin/env python3
"""Attach files to a Gitea Release. Same SHA-256 skips. Different bytes fail."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any


def sha256_bytes(data: bytes) -> str:
	return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
	h = hashlib.sha256()
	with path.open("rb") as f:
		for chunk in iter(lambda: f.read(1024 * 1024), b""):
			h.update(chunk)
	return h.hexdigest()


def decide_with_hash(
	local_hash: str, name: str, remote_by_name: dict[str, str]
) -> str:
	"""Return upload, skip, or conflict. remote_by_name maps name -> sha256 hex."""
	if name not in remote_by_name:
		return "upload"
	if remote_by_name[name].lower() == local_hash.lower():
		return "skip"
	return "conflict"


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


class GiteaClient:
	def __init__(self, base: str, token: str, owner: str, repo: str) -> None:
		self.base = base.rstrip("/")
		parsed = _validate_http_url(self.base)
		self._origin = (parsed.scheme.lower(), parsed.netloc.lower())
		self._opener = urllib.request.build_opener(_SafeRedirectHandler(self._origin))
		self.token = token
		self.owner = owner
		self.repo = repo
		self.uploads: list[str] = []

	def _req(
		self,
		method: str,
		path: str,
		data: bytes | None = None,
		headers: dict[str, str] | None = None,
	) -> tuple[int, bytes]:
		url = f"{self.base}{path}"
		_validate_http_url(url)
		hdrs = {"Authorization": f"token {self.token}", "User-Agent": "OpenWatch-attach_release/1.0"}
		if headers:
			hdrs.update(headers)
		req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
		try:
			with self._opener.open(req, timeout=HTTP_TIMEOUT) as resp:
				return int(resp.status), resp.read()
		except urllib.error.HTTPError as e:
			return int(e.code), e.read()

	def list_assets(self, release_id: int) -> list[dict[str, Any]]:
		code, body = self._req(
			"GET",
			f"/api/v1/repos/{self.owner}/{self.repo}/releases/{release_id}/assets",
		)
		if code != 200:
			raise SystemExit(f"list assets HTTP {code}: {body[:500]!r}")
		return json.loads(body.decode())

	def download_asset(self, asset: dict[str, Any]) -> bytes:
		url = asset.get("browser_download_url")
		if url:
			parsed = _validate_http_url(url)
			hdrs = {"User-Agent": "OpenWatch-attach_release/1.0"}
			if (parsed.scheme.lower(), parsed.netloc.lower()) == self._origin:
				hdrs["Authorization"] = f"token {self.token}"
			req = urllib.request.Request(url, headers=hdrs)
			with self._opener.open(req, timeout=HTTP_TIMEOUT) as resp:
				return resp.read()
		aid = asset["id"]
		code, body = self._req(
			"GET",
			f"/api/v1/repos/{self.owner}/{self.repo}/releases/assets/{aid}",
		)
		if code != 200:
			raise SystemExit(f"download asset HTTP {code}: {body[:500]!r}")
		return body

	def upload_asset(self, release_id: int, path: Path, name: str) -> int:
		boundary = "----OpenWatchAttachBoundary"
		file_bytes = path.read_bytes()
		body = b"".join(
			[
				f"--{boundary}\r\n".encode(),
				(
					f'Content-Disposition: form-data; name="attachment"; '
					f'filename="{name}"\r\n'
				).encode(),
				b"Content-Type: application/octet-stream\r\n\r\n",
				file_bytes,
				b"\r\n",
				f"--{boundary}--\r\n".encode(),
			]
		)
		qname = urllib.parse.quote(name)
		code, resp = self._req(
			"POST",
			f"/api/v1/repos/{self.owner}/{self.repo}/releases/{release_id}/assets?name={qname}",
			data=body,
			headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
		)
		self.uploads.append(name)
		if code not in (200, 201):
			sys.stderr.write(f"upload {name}: HTTP {code}\n{resp[:800]!r}\n")
		return code


def remote_hashes(
	client: GiteaClient, assets: list[dict[str, Any]], names: set[str]
) -> dict[str, str]:
	out: dict[str, str] = {}
	for asset in assets:
		name = asset.get("name")
		if name not in names:
			continue
		out[str(name)] = sha256_bytes(client.download_asset(asset))
	return out


def attach_files(
	client: GiteaClient,
	release_id: int,
	files: list[Path],
	*,
	dry_run: bool,
) -> int:
	assets = client.list_assets(release_id)
	names = {p.name for p in files}
	existing = {a.get("name") for a in assets if a.get("name") in names}
	remote: dict[str, str] = {}
	if existing:
		remote = remote_hashes(client, assets, {str(n) for n in existing})

	exit_code = 0
	for path in files:
		if not path.is_file():
			sys.stderr.write(f"missing file: {path}\n")
			return 1
		local = sha256_file(path)
		action = decide_with_hash(local, path.name, remote)
		print(f"{path.name}: {action} sha256={local}")
		if action == "skip":
			continue
		if action == "conflict":
			sys.stderr.write(
				f"{path.name}: remote asset hash differs from local; refusing upload\n"
			)
			exit_code = 1
			continue
		if dry_run:
			print(f"{path.name}: dry-run would upload")
			continue
		code = client.upload_asset(release_id, path, path.name)
		if code not in (200, 201):
			exit_code = 1
	return exit_code


def main(argv: list[str] | None = None) -> int:
	p = argparse.ArgumentParser(description=__doc__)
	p.add_argument("--release-id", type=int, required=True)
	p.add_argument("--file", action="append", dest="files", required=True)
	p.add_argument("--dry-run", action="store_true")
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
	if not args.server or not args.token or not args.owner or not args.repo:
		sys.stderr.write(
			"need --server/--token/--owner/--repo or GITHUB_SERVER_URL, "
			"GITEA_TOKEN/GITHUB_TOKEN, GITHUB_REPOSITORY\n"
		)
		return 2
	client = GiteaClient(args.server, args.token, args.owner, args.repo)
	return attach_files(
		client, args.release_id, [Path(f) for f in args.files], dry_run=args.dry_run
	)


if __name__ == "__main__":
	raise SystemExit(main())
