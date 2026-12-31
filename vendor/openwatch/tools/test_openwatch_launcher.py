#!/usr/bin/env python3
"""Dry-run tests for tools/OpenWatchLauncher and the launcher pack layout."""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OWL = ROOT / "tools" / "OpenWatchLauncher"
PACK = ROOT / "tools" / "pack-launcher.sh"


def zpath(path):
	return "Z:" + os.path.realpath(path).replace("/", "\\")


@unittest.skipIf(os.name == "nt", "POSIX bash launcher tests require Unix")
class OpenWatchLauncherDryRun(unittest.TestCase):
	def setUp(self):
		self.tmp = tempfile.TemporaryDirectory()
		self.folder = Path(self.tmp.name)
		shutil.copy(OWL, self.folder / "OpenWatchLauncher")
		os.chmod(self.folder / "OpenWatchLauncher", 0o755)
		self.exe = self.folder / "openwatch.exe"
		self.exe.write_text("exe\n", encoding="utf-8")
		os.chmod(self.exe, 0o755)
		self.password = self.folder / "join-password.txt"
		self.game = self.folder / "client.exe"
		self.password.write_text("secret\n", encoding="utf-8")
		self.game.write_text("exe\n", encoding="utf-8")

	def tearDown(self):
		self.tmp.cleanup()

	def write_env(self, extra="", *, password="secret", password_file=None):
		lines = [
			"host=192.0.2.1:13726",
			"account=player",
			"game=%s" % self.game,
		]
		if password_file is not None:
			lines.insert(2, "password_file=%s" % password_file)
		elif password is not None:
			lines.insert(2, "password=%s" % password)
		if extra:
			lines.append(extra.rstrip("\n"))
		(self.folder / "OpenWatchLauncher.env").write_text(
			"\n".join(lines) + "\n", encoding="utf-8"
		)

	def run_owl(self, *args, env=None):
		run_env = {**os.environ, "OPENWATCH_DRY_RUN": "1"}
		if env:
			run_env.update(env)
		return subprocess.run(
			[str(self.folder / "OpenWatchLauncher"), *args],
			cwd=self.folder,
			capture_output=True,
			text=True,
			env=run_env,
		)

	def test_dry_run_builds_join_argv_from_password(self):
		self.write_env(password="secret")
		r = self.run_owl()
		self.assertEqual(r.returncode, 0, r.stderr)
		lines = [ln for ln in r.stdout.splitlines() if ln]
		self.assertEqual(lines[0], zpath(self.exe))
		self.assertEqual(
			lines[1:6],
			["join", "192.0.2.1:13726", "--account", "player", "--password-file"],
		)
		pw_path = Path(lines[6].replace("Z:", "").replace("\\", "/"))
		self.assertTrue(lines[6].startswith("Z:"))
		self.assertNotEqual(pw_path, self.password)
		self.assertFalse(pw_path.exists(), "temporary password file must be deleted on exit")
		self.assertEqual(lines[7:], ["--game", zpath(self.game)])

	def test_dry_run_builds_join_argv_from_password_file(self):
		self.write_env(password=None, password_file=self.password)
		r = self.run_owl()
		self.assertEqual(r.returncode, 0, r.stderr)
		lines = [ln for ln in r.stdout.splitlines() if ln]
		self.assertEqual(
			lines,
			[
				zpath(self.exe),
				"join",
				"192.0.2.1:13726",
				"--account",
				"player",
				"--password-file",
				zpath(self.password),
				"--game",
				zpath(self.game),
			],
		)

	def test_rejects_password_and_password_file(self):
		(self.folder / "OpenWatchLauncher.env").write_text(
			"host=h:1\naccount=a\npassword=x\npassword_file=%s\ngame=%s\n"
			% (self.password, self.game),
			encoding="utf-8",
		)
		r = self.run_owl()
		self.assertNotEqual(r.returncode, 0)
		self.assertIn("only one of password and password_file", r.stderr)

	def test_dry_run_adds_dll_when_set(self):
		dll = self.folder / "openwatch.dll"
		dll.write_text("dll\n", encoding="utf-8")
		self.write_env("dll=%s\n" % dll)
		r = self.run_owl()
		self.assertEqual(r.returncode, 0, r.stderr)
		lines = r.stdout.splitlines()
		self.assertIn("--dll", lines)
		self.assertEqual(lines[lines.index("--dll") + 1], zpath(dll))

	def test_quoted_game_path(self):
		spaced = self.folder / "ow dir"
		spaced.mkdir()
		game = spaced / "client.exe"
		game.write_text("exe\n", encoding="utf-8")
		(self.folder / "OpenWatchLauncher.env").write_text(
			'host=host:13726\naccount=a\npassword=x\ngame="%s"\n' % game,
			encoding="utf-8",
		)
		r = self.run_owl()
		self.assertEqual(r.returncode, 0, r.stderr)
		self.assertEqual(r.stdout.splitlines()[-1], zpath(game))

	def test_missing_env_file(self):
		r = self.run_owl()
		self.assertNotEqual(r.returncode, 0)
		self.assertIn("OpenWatchLauncher.env", r.stderr)

	def test_missing_game_file(self):
		self.write_env()
		self.game.unlink()
		r = self.run_owl()
		self.assertNotEqual(r.returncode, 0)
		self.assertIn("not found", r.stderr)

	def test_empty_host(self):
		(self.folder / "OpenWatchLauncher.env").write_text(
			"host=\naccount=player\npassword=secret\ngame=%s\n" % self.game,
			encoding="utf-8",
		)
		r = self.run_owl()
		self.assertNotEqual(r.returncode, 0)
		self.assertIn("host", r.stderr)

	def test_prefers_openwatch_server_exe(self):
		server = self.folder / "OpenWatchServer.exe"
		server.write_text("server\n", encoding="utf-8")
		os.chmod(server, 0o755)
		self.write_env()
		r = self.run_owl()
		self.assertEqual(r.returncode, 0, r.stderr)
		self.assertEqual(r.stdout.splitlines()[0], zpath(server))

	def test_dry_run_does_not_need_proton(self):
		self.write_env()
		r = self.run_owl(
			env={
				"PROTON": "/nonexistent/proton",
				"STEAM_LINUX_RUNTIME": "/nonexistent/slr",
			}
		)
		self.assertEqual(r.returncode, 0, r.stderr)


@unittest.skipIf(os.name == "nt", "POSIX bash launcher tests require Unix")
class PackLauncher(unittest.TestCase):
	def test_zip_ships_windows_gui_without_linux_cli_or_server(self):
		build = ROOT / "build"
		dist = ROOT / "dist"
		needed = [build / "OpenWatchLauncher.exe"]
		created = []
		zip_path = dist / "openwatch-launcher-v0.0.0-owctest.zip"
		sums = dist / "SHA256SUMS.txt"
		old_sums = sums.read_bytes() if sums.is_file() else None
		try:
			build.mkdir(exist_ok=True)
			for path in needed:
				if not path.is_file():
					path.write_bytes(b"dummy")
					created.append(path)
			r = subprocess.run(
				["bash", str(PACK)],
				cwd=ROOT,
				capture_output=True,
				text=True,
				env={**os.environ, "TAG": "v0.0.0-owctest"},
			)
			self.assertEqual(r.returncode, 0, r.stderr or r.stdout)
			self.assertTrue(zip_path.is_file())
			names = zipfile.ZipFile(zip_path).namelist()
			self.assertIn("windows-gui/OpenWatchLauncher.exe", names)
			self.assertIn("windows-gui/JOIN.txt", names)
			self.assertIn("windows-gui/LICENSE", names)
			self.assertIn("windows-gui/NOTICE", names)
			self.assertIn("windows-gui/LICENSES/LicenseRef-OpenWatch-Snapshot-1.0.txt", names)
			self.assertIn("README.txt", names)
			self.assertFalse(any(name.startswith("linux-cli/") for name in names))
			for banned in (
				"OpenWatchServer.exe",
				"openwatch.exe",
				"OpenWatchServer",
			):
				self.assertFalse(
					any(name.endswith("/" + banned) or name == banned for name in names),
					banned,
				)
			join = zipfile.ZipFile(zip_path).read("windows-gui/JOIN.txt").decode("utf-8")
			self.assertIn("OpenWatchLauncher.exe", join)
			self.assertIn("OpenWatch Snapshot License v1.0", join)
			readme = zipfile.ZipFile(zip_path).read("README.txt").decode("utf-8")
			self.assertIn("windows-gui/", readme)
			self.assertIn("OpenWatch Snapshot License v1.0", readme)
			self.assertNotIn("linux-cli/", readme)
		finally:
			for path in created:
				path.unlink(missing_ok=True)
			zip_path.unlink(missing_ok=True)
			if old_sums is None:
				sums.unlink(missing_ok=True)
			else:
				sums.write_bytes(old_sums)


if __name__ == "__main__":
	unittest.main()
