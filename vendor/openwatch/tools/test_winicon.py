# SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
# SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

"""Tests for tools/winicon.py Windows .ico and x86-64 COFF .syso icon generation."""

import os
import struct
import tempfile
import unittest

import winicon


class WinIconTests(unittest.TestCase):
    def test_ico_contains_all_png_resolutions(self):
        entries = winicon.render_icon_pngs((16, 32, 256))
        ico = winicon.build_ico_bytes(entries)
        reserved, kind, count = struct.unpack_from("<HHH", ico, 0)
        self.assertEqual((reserved, kind, count), (0, 1, 3))
        dims = []
        for i in range(count):
            w, h, _, _, planes, bpp, size, off = struct.unpack_from("<BBBBHHII", ico, 6 + i * 16)
            self.assertEqual((planes, bpp), (1, 32))
            self.assertEqual(ico[off:off + 8], b"\x89PNG\r\n\x1a\n")
            self.assertGreater(size, 64)
            dims.append((w, h))
        self.assertEqual(dims, [(16, 16), (32, 32), (0, 0)])

    def test_pure_python_coff_rsrc_header_and_relocs(self):
        entries = winicon.render_icon_pngs((16, 32))
        coff = winicon.build_rsrc_coff_amd64(entries)
        machine, nsect, _, sym_off, nsyms, _, _ = struct.unpack_from("<HHIIIHH", coff, 0)
        self.assertEqual((machine, nsect, nsyms), (0x8664, 1, 1))
        name, _, _, raw_sz, raw_off, rel_off, _, nrel, _, chars = struct.unpack_from("<8sIIIIIIHHI", coff, 20)
        self.assertEqual(name.rstrip(b"\x00"), b".rsrc")
        self.assertEqual(nrel, 3)  # 2 RT_ICON + 1 RT_GROUP_ICON
        self.assertGreater(raw_sz, 128)
        self.assertEqual(rel_off, raw_off + raw_sz)
        self.assertEqual(sym_off, rel_off + nrel * 10)
        self.assertEqual(chars, 0x40000040)

    def test_write_launcher_syso_produces_valid_amd64_coff(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = os.path.join(tmp, "icon.syso")
            winicon.write_launcher_syso(out)
            with open(out, "rb") as fh:
                raw = fh.read()
            machine, nsect = struct.unpack_from("<HH", raw, 0)
            self.assertEqual(machine, 0x8664)
            self.assertGreaterEqual(nsect, 1)


if __name__ == "__main__":
    unittest.main()
