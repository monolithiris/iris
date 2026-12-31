#!/usr/bin/env python3
"""Compare a running container's RepoDigest to a registry tag digest."""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
import urllib.parse

import image_tags_match


def inspect_repo_digests(container: str) -> list[str]:
	image = subprocess.check_output(
		["docker", "container", "inspect", "--format", "{{.Image}}", container],
		text=True,
		timeout=30,
	).strip()
	if not image:
		return []
	out = subprocess.check_output(
		["docker", "image", "inspect", "--format", "{{json .RepoDigests}}", image],
		text=True,
		timeout=30,
	).strip()
	data = json.loads(out)
	if not data:
		return []
	return list(data)


def digest_from_repo_digest(entry: str) -> str:
	# name@sha256:hex
	if "@" not in entry:
		raise ValueError(entry)
	return entry.split("@", 1)[1]


def _normalize_host(host: str) -> str:
	h = host.strip().lower()
	for prefix in ("https://", "http://"):
		if h.startswith(prefix):
			h = h[len(prefix):]
	return h.strip("/")


def container_matches_tag(
	repo_digests: list[str], tag_digest: str, repository: str, host: str = ""
) -> bool:
	want = tag_digest.lower()
	want_repo = repository.lower().strip("/")
	want_host = _normalize_host(host)
	for entry in repo_digests:
		if "@" not in entry:
			continue
		repo_part = entry.split("@", 1)[0].lower()
		try:
			digest = digest_from_repo_digest(entry)
		except ValueError:
			continue
		if want_host:
			if repo_part != f"{want_host}/{want_repo}":
				continue
		else:
			if repo_part != want_repo and not repo_part.endswith("/" + want_repo):
				continue
		if digest.lower() == want:
			return True
	return False


def main(argv: list[str] | None = None) -> int:
	p = argparse.ArgumentParser(description=__doc__)
	p.add_argument("--tag", required=True, help="SemVer tag including v")
	p.add_argument("--container", default="openwatch")
	p.add_argument("--host", default=os.environ.get("REGISTRY_HOST", ""))
	p.add_argument("--repository", default="openwatch/openwatch")
	p.add_argument("--user", default=os.environ.get("REGISTRY_USER", ""))
	p.add_argument("--token", default=os.environ.get("REGISTRY_TOKEN", ""))
	args = p.parse_args(argv)
	raw = args.host.strip()
	try:
		parsed = urllib.parse.urlsplit(raw if "://" in raw else "https://" + raw)
		port = parsed.port
	except ValueError:
		p.error("invalid registry host or port")
	if (parsed.scheme != "https" or not parsed.hostname or parsed.username is not None
			or parsed.path not in ("", "/") or parsed.query or parsed.fragment
			or parsed.netloc.endswith(":") or port == 0 or any(c.isspace() for c in raw)):
		p.error("use an HTTPS registry host with an optional port")
	args.host = parsed.netloc.lower()

	try:
		repo_digests = inspect_repo_digests(args.container)
	except (OSError, subprocess.SubprocessError, ValueError):
		sys.stderr.write(f"cannot inspect container or image: {args.container}\n")
		return 1
	if not repo_digests:
		sys.stderr.write(f"container {args.container} has empty RepoDigests\n")
		return 1

	client = image_tags_match.RegistryClient(args.host, args.user, args.token)
	tag_digest = client.manifest_digest(args.repository, args.tag)
	print(f"tag {args.repository}:{args.tag} {tag_digest}")
	print(f"container RepoDigests {repo_digests}")
	if not container_matches_tag(repo_digests, tag_digest, args.repository, host=args.host):
		sys.stderr.write("container digest does not match tag\n")
		return 1
	return 0


if __name__ == "__main__":
	raise SystemExit(main())
