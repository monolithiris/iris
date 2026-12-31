#!/usr/bin/env python3
"""Fail unless the named registry tags share one Docker-Content-Digest."""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request


ACCEPT = (
	"application/vnd.docker.distribution.manifest.v2+json,"
	"application/vnd.oci.image.manifest.v1+json,"
	"application/vnd.docker.distribution.manifest.list.v2+json,"
	"application/vnd.oci.image.index.v1+json"
)


def digest_from_headers_or_body(headers: dict[str, str], body: bytes) -> str:
	for key, val in headers.items():
		if key.lower() == "docker-content-digest":
			return val.strip()
	return "sha256:" + hashlib.sha256(body).hexdigest()


def parse_www_auth(header: str) -> dict[str, str]:
	# Bearer realm="...",service="...",scope="..."
	out: dict[str, str] = {}
	if not header.lower().startswith("bearer "):
		return out
	parts = header[7:]
	for piece in parts.split(","):
		piece = piece.strip()
		if "=" not in piece:
			continue
		k, v = piece.split("=", 1)
		out[k.strip()] = v.strip().strip('"')
	return out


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


class RegistryClient:
	def __init__(self, host: str, user: str, token: str) -> None:
		self.host = host
		self._registry_host = (
			urllib.parse.urlparse(f"https://{host}").hostname or ""
		).lower()
		self.user = user
		self.token = token
		self._bearer: str | None = None

	def _raw(
		self, url: str, headers: dict[str, str]
	) -> tuple[int, dict[str, str], bytes]:
		parsed = _validate_http_url(url)
		origin = (parsed.scheme.lower(), parsed.netloc.lower())
		opener = urllib.request.build_opener(_SafeRedirectHandler(origin))
		req = urllib.request.Request(url, headers=headers, method="GET")
		try:
			with opener.open(req, timeout=HTTP_TIMEOUT) as resp:
				hdrs = {k: v for k, v in resp.headers.items()}
				return int(resp.status), hdrs, resp.read()
		except urllib.error.HTTPError as e:
			hdrs = {k: v for k, v in e.headers.items()} if e.headers else {}
			return int(e.code), hdrs, e.read()

	def _auth_headers(self) -> dict[str, str]:
		h = {
			"User-Agent": "OpenWatch-image_tags_match/1.0",
			"Accept": ACCEPT,
		}
		if self._bearer:
			h["Authorization"] = f"Bearer {self._bearer}"
		elif self.user and self.token:
			basic = base64.b64encode(
				f"{self.user}:{self.token}".encode()
			).decode()
			h["Authorization"] = f"Basic {basic}"
		return h

	def _fetch_bearer(self, www: str) -> None:
		fields = parse_www_auth(www)
		realm = fields.get("realm")
		if not realm:
			return
		parsed = _validate_http_url(realm)
		realm_host = (parsed.hostname or "").lower()
		if not self._registry_host or realm_host != self._registry_host:
			raise SystemExit(
				f"refusing auth realm on unexpected host {realm_host!r} "
				f"(expected {self._registry_host!r})"
			)
		if parsed.scheme != "https" and realm_host not in _LOOPBACK_HOSTS:
			raise SystemExit(f"refusing non-HTTPS auth realm: {realm!r}")
		q = {}
		if "service" in fields:
			q["service"] = fields["service"]
		if "scope" in fields:
			q["scope"] = fields["scope"]
		url = realm + ("?" + urllib.parse.urlencode(q) if q else "")
		hdrs = {"User-Agent": "OpenWatch-image_tags_match/1.0"}
		if self.user and self.token:
			basic = base64.b64encode(
				f"{self.user}:{self.token}".encode()
			).decode()
			hdrs["Authorization"] = f"Basic {basic}"
		code, _, body = self._raw(url, hdrs)
		if code != 200:
			raise SystemExit(f"registry token HTTP {code}: {body[:300]!r}")
		data = json.loads(body.decode())
		self._bearer = data.get("token") or data.get("access_token")

	def manifest_digest(self, repository: str, reference: str) -> str:
		url = f"https://{self.host}/v2/{repository}/manifests/{urllib.parse.quote(reference, safe='')}"
		code, hdrs, body = self._raw(url, self._auth_headers())
		if code == 401:
			www = hdrs.get("WWW-Authenticate") or hdrs.get("Www-Authenticate") or ""
			self._fetch_bearer(www)
			code, hdrs, body = self._raw(url, self._auth_headers())
		if code != 200:
			raise SystemExit(
				f"manifest {repository}:{reference} HTTP {code}: {body[:300]!r}"
			)
		return digest_from_headers_or_body(hdrs, body)


def digests_match(digests: list[str]) -> bool:
	if not digests:
		return False
	first = digests[0].lower()
	return all(d.lower() == first for d in digests)


def main(argv: list[str] | None = None) -> int:
	p = argparse.ArgumentParser(description=__doc__)
	p.add_argument("--host", default=os.environ.get("REGISTRY_HOST", ""))
	p.add_argument("--repository", default="openwatch/openwatch")
	p.add_argument("--tag", required=True, help="SemVer tag including v")
	p.add_argument("--sha", help="full commit SHA for sha-<sha> tag")
	p.add_argument(
		"--mutable",
		action="store_true",
		help="also require :latest and :main to match",
	)
	p.add_argument("--user", default=os.environ.get("REGISTRY_USER", ""))
	p.add_argument("--token", default=os.environ.get("REGISTRY_TOKEN", ""))
	args = p.parse_args(argv)
	if not args.host:
		p.error("--host or REGISTRY_HOST is required")
	refs = [args.tag]
	if args.sha:
		refs.append(f"sha-{args.sha}")
	if args.mutable:
		refs.extend(["latest", "main"])
	client = RegistryClient(args.host, args.user, args.token)
	found: list[tuple[str, str]] = []
	for ref in refs:
		d = client.manifest_digest(args.repository, ref)
		print(f"{args.repository}:{ref} {d}")
		found.append((ref, d))
	ok = digests_match([d for _, d in found])
	if not ok:
		sys.stderr.write("image tag digests differ\n")
		return 1
	return 0


if __name__ == "__main__":
	raise SystemExit(main())
