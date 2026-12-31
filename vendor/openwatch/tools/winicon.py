# SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
# SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

"""Generate the multi-resolution Windows .ico and x86-64 COFF .syso icon resource for OpenWatchLauncher.

Pure Python standard library (zero external packages, zero binary assets tracked in git). Renders the exact
OpenWatch Ring + Chevron community mark (docs/assets/openwatch-mark.svg) with 4x4 supersampled anti-aliasing
into standard PNG-compressed Windows icon entries (16, 24, 32, 48, 64, 128, 256 px), and builds an x86-64
COFF .rsrc object (.syso) using rc.exe+cvtres.exe, mingw windres, or a deterministic pure-Python COFF writer.
"""

import math
import os
import shutil
import struct
import subprocess
import tempfile
import zlib

ICON_SIZES = (16, 24, 32, 48, 64, 128, 256)

# Palette matching docs/assets/openwatch-mark.svg and cmd/openwatch/launcher_brand_windows.go.
TILE_RGB = (0x12, 0x14, 0x18)
RING_RGB = (0xFF, 0xB2, 0x1C)
CHEV_RGB = (0xFF, 0xFF, 0xFF)


def _dist_seg(px, py, x1, y1, x2, y2):
    dx, dy = x2 - x1, y2 - y1
    l2 = dx * dx + dy * dy
    if l2 == 0.0:
        return math.hypot(px - x1, py - y1)
    t = max(0.0, min(1.0, ((px - x1) * dx + (py - y1) * dy) / l2))
    return math.hypot(px - (x1 + t * dx), py - (y1 + t * dy))


def _in_rounded_rect(x, y, size=40.0, r=9.0):
    cx = min(max(x, r), size - r)
    cy = min(max(y, r), size - r)
    return (x - cx) ** 2 + (y - cy) ** 2 <= r * r


def _in_open_ring(x, y):
    # Matches <circle cx="20" cy="20" r="13" stroke-width="4" stroke-dasharray="60 21.7" transform="rotate(-62 20 20)"/>
    dx, dy = x - 20.0, y - 20.0
    dist = math.hypot(dx, dy)
    if abs(dist - 13.0) > 2.0:
        return False
    # Angle in SVG coordinates (0 deg = +X, clockwise = +Y), shifted by -62 deg start angle.
    ang = (math.degrees(math.atan2(dy, dx)) + 62.0) % 360.0
    arc_deg = 360.0 * 60.0 / (2.0 * math.pi * 13.0)  # ~264.44 deg
    return ang <= arc_deg


def _in_chevron(x, y):
    # Matches <path d="M15.2 25.6 20 14.4l4.8 11.2" stroke-width="3.2" stroke-linejoin="round"/>
    half = 1.6
    d1 = _dist_seg(x, y, 15.2, 25.6, 20.0, 14.4)
    d2 = _dist_seg(x, y, 20.0, 14.4, 24.8, 25.6)
    return min(d1, d2) <= half


def render_rgba(size, supersample=4):
    """Render size x size RGBA bytes of the OpenWatch Ring + Chevron mark."""
    out = bytearray(size * size * 4)
    inv_n = 1.0 / (supersample * supersample)
    scale = 40.0 / size
    step = 1.0 / supersample
    half = 0.5 * step

    for py in range(size):
        row_off = py * size * 4
        for px in range(size):
            r_acc = g_acc = b_acc = a_acc = 0.0
            for sy in range(supersample):
                y = (py + sy * step + half) * scale
                for sx in range(supersample):
                    x = (px + sx * step + half) * scale
                    if not _in_rounded_rect(x, y):
                        continue
                    a_acc += 1.0
                    if _in_chevron(x, y):
                        r_acc += CHEV_RGB[0]
                        g_acc += CHEV_RGB[1]
                        b_acc += CHEV_RGB[2]
                    elif _in_open_ring(x, y):
                        r_acc += RING_RGB[0]
                        g_acc += RING_RGB[1]
                        b_acc += RING_RGB[2]
                    else:
                        r_acc += TILE_RGB[0]
                        g_acc += TILE_RGB[1]
                        b_acc += TILE_RGB[2]
            if a_acc > 0.0:
                idx = row_off + px * 4
                out[idx] = min(255, int(round(r_acc / a_acc)))
                out[idx + 1] = min(255, int(round(g_acc / a_acc)))
                out[idx + 2] = min(255, int(round(b_acc / a_acc)))
                out[idx + 3] = min(255, int(round(255.0 * a_acc * inv_n)))
    return bytes(out)


def _png_chunk(tag, payload):
    crc = zlib.crc32(tag + payload) & 0xFFFFFFFF
    return struct.pack(">I", len(payload)) + tag + payload + struct.pack(">I", crc)


def encode_png(size, rgba):
    """Encode size x size RGBA bytes as a standard 8-bit RGBA PNG."""
    raw = bytearray()
    stride = size * 4
    for y in range(size):
        raw.append(0)  # Filter type 0 (None)
        raw.extend(rgba[y * stride:(y + 1) * stride])
    ihdr = struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0)
    idat = zlib.compress(bytes(raw), 9)
    return (
        b"\x89PNG\r\n\x1a\n"
        + _png_chunk(b"IHDR", ihdr)
        + _png_chunk(b"IDAT", idat)
        + _png_chunk(b"IEND", b"")
    )


def render_icon_pngs(sizes=ICON_SIZES):
    """Return list of (size, png_bytes) for each icon resolution."""
    out = []
    for sz in sizes:
        ss = 4 if sz <= 64 else 2
        out.append((sz, encode_png(sz, render_rgba(sz, supersample=ss))))
    return out


def build_ico_bytes(entries=None):
    """Build a multi-size PNG-compressed Windows .ico binary."""
    if entries is None:
        entries = render_icon_pngs()
    count = len(entries)
    header = struct.pack("<HHH", 0, 1, count)
    dir_entries = bytearray()
    offset = 6 + count * 16
    blobs = bytearray()
    for sz, png_data in entries:
        dim = 0 if sz >= 256 else sz
        dir_entries.extend(struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(png_data), offset))
        blobs.extend(png_data)
        offset += len(png_data)
    return header + bytes(dir_entries) + bytes(blobs)


def build_rsrc_coff_amd64(entries=None):
    """Build a standalone x86-64 COFF .syso object with a Win32 .rsrc section for RT_ICON + RT_GROUP_ICON.

    Uses standard IMAGE_REL_AMD64_ADDR32NB (type 3) relocations against the .rsrc section symbol so both
    the Go linker and ld/link.exe resolve every resource DataRVA identically on Windows and Linux cross-builds.
    """
    if entries is None:
        entries = render_icon_pngs()

    # Build GRPICONDIR payload for RT_GROUP_ICON (type 14, id 1, lang 0x0409).
    grp = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
    for idx, (sz, png_data) in enumerate(entries, start=1):
        dim = 0 if sz >= 256 else sz
        grp.extend(struct.pack("<BBBBHHIH", dim, dim, 0, 0, 1, 32, len(png_data), idx))
    grp_bytes = bytes(grp)

    # Resource tree:
    #   Root -> [RT_ICON (3), RT_GROUP_ICON (14)]
    #   RT_ICON -> [1..N] -> [lang 0x0409] -> DataEntry -> png_bytes
    #   RT_GROUP_ICON -> [1] -> [lang 0x0409] -> DataEntry -> grp_bytes
    type_trees = [
        (3, [(idx, png_data) for idx, (_, png_data) in enumerate(entries, start=1)]),
        (14, [(1, grp_bytes)]),
    ]

    def dir_hdr(n_id):
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n_id)

    def dir_entry(entry_id, offset_or_subdir, is_dir):
        val = offset_or_subdir | (0x80000000 if is_dir else 0)
        return struct.pack("<II", entry_id, val)

    # Compute exact layout inside .rsrc.
    rsrc = bytearray()
    # 1. Root directory
    root_size = 16 + len(type_trees) * 8
    rsrc.extend(b"\x00" * root_size)

    type_dir_offsets = {}
    for res_type, items in type_trees:
        type_dir_offsets[res_type] = len(rsrc)
        rsrc.extend(b"\x00" * (16 + len(items) * 8))

    lang_dir_offsets = {}
    for res_type, items in type_trees:
        for res_id, _ in items:
            lang_dir_offsets[(res_type, res_id)] = len(rsrc)
            rsrc.extend(b"\x00" * (16 + 8))

    data_entry_offsets = {}
    for res_type, items in type_trees:
        for res_id, _ in items:
            data_entry_offsets[(res_type, res_id)] = len(rsrc)
            rsrc.extend(b"\x00" * 16)

    data_blob_offsets = {}
    for res_type, items in type_trees:
        for res_id, blob in items:
            while len(rsrc) % 4 != 0:
                rsrc.append(0)
            data_blob_offsets[(res_type, res_id)] = len(rsrc)
            rsrc.extend(blob)
    while len(rsrc) % 4 != 0:
        rsrc.append(0)

    # Fill directories & data entries; record IMAGE_REL_AMD64_ADDR32NB relocations for every DataEntry.OffsetToData.
    pos = 0
    rsrc[pos:pos + 16] = dir_hdr(len(type_trees))
    pos += 16
    for res_type, _ in type_trees:
        rsrc[pos:pos + 8] = dir_entry(res_type, type_dir_offsets[res_type], True)
        pos += 8

    for res_type, items in type_trees:
        tpos = type_dir_offsets[res_type]
        rsrc[tpos:tpos + 16] = dir_hdr(len(items))
        tpos += 16
        for res_id, _ in items:
            rsrc[tpos:tpos + 8] = dir_entry(res_id, lang_dir_offsets[(res_type, res_id)], True)
            tpos += 8

    relocs = []
    for res_type, items in type_trees:
        for res_id, blob in items:
            lpos = lang_dir_offsets[(res_type, res_id)]
            rsrc[lpos:lpos + 16] = dir_hdr(1)
            rsrc[lpos + 16:lpos + 24] = dir_entry(0x0409, data_entry_offsets[(res_type, res_id)], False)

            dpos = data_entry_offsets[(res_type, res_id)]
            bpos = data_blob_offsets[(res_type, res_id)]
            # DataEntry: OffsetToData (RVA via ADDR32NB reloc from .rsrc), Size, CodePage, Reserved
            rsrc[dpos:dpos + 16] = struct.pack("<IIII", bpos, len(blob), 0, 0)
            relocs.append((dpos, 0, 3))  # VirtualAddress=dpos, SymbolTableIndex=0 (.rsrc), Type=IMAGE_REL_AMD64_ADDR32NB

    # Assemble x86-64 COFF file: Header (20) + 1 SectionHeader (40) + RawData + Relocs + SymbolTable (18) + StringTable (4).
    raw_offset = 20 + 40
    reloc_offset = raw_offset + len(rsrc)
    sym_offset = reloc_offset + len(relocs) * 10

    coff_hdr = struct.pack("<HHIIIHH", 0x8664, 1, 0, sym_offset, 1, 0, 0)
    sect_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,             # VirtualSize
        0,             # VirtualAddress
        len(rsrc),     # SizeOfRawData
        raw_offset,    # PointerToRawData
        reloc_offset,  # PointerToRelocations
        0,             # PointerToLinenumbers
        len(relocs),   # NumberOfRelocations
        0,             # NumberOfLinenumbers
        0x40000040,    # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    reloc_bytes = b"".join(struct.pack("<IIH", va, sym, rtype) for va, sym, rtype in relocs)
    # Symbol 0: .rsrc section symbol (Class=IMAGE_SYM_CLASS_STATIC=3, SectionNumber=1)
    sym_bytes = struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    str_table = struct.pack("<I", 4)
    return coff_hdr + sect_hdr + bytes(rsrc) + reloc_bytes + sym_bytes + str_table


def write_launcher_syso(out_path, env=None):
    """Write an x86-64 Windows icon resource .syso compatible with Go's PE linker.

    Prefers GNU windres (MinGW-w64) when available and falls back to the deterministic pure-Python
    build_rsrc_coff_amd64() generator. Avoids MSVC cvtres.exe because Go's COFF reader rejects
    cvtres's absolute @feat.00 symbol (sectnum < 0).
    """
    entries = render_icon_pngs()
    ico_bytes = build_ico_bytes(entries)

    with tempfile.TemporaryDirectory(prefix="ow-icon-") as tmp:
        ico_path = os.path.join(tmp, "openwatch.ico")
        rc_path = os.path.join(tmp, "openwatch.rc")
        with open(ico_path, "wb") as fh:
            fh.write(ico_bytes)
        with open(rc_path, "w", encoding="ascii") as fh:
            fh.write('1 ICON "openwatch.ico"\n')

        run_env = env or os.environ
        windres = (
            shutil.which("x86_64-w64-mingw32-windres", path=run_env.get("PATH"))
            or shutil.which("windres", path=run_env.get("PATH"))
        )
        if windres:
            r = subprocess.run([windres, "-O", "coff", "-F", "pe-x86-64", rc_path, out_path],
                               cwd=tmp, env=run_env, capture_output=True, text=True)
            if r.returncode == 0 and os.path.isfile(out_path):
                return out_path

    with open(out_path, "wb") as fh:
        fh.write(build_rsrc_coff_amd64(entries))
    return out_path


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser(description="Generate OpenWatch Windows icon (.ico or .syso)")
    parser.add_argument("--ico", help="write multi-resolution Windows .ico file")
    parser.add_argument("--syso", help="write x86-64 COFF .syso icon resource object")
    args = parser.parse_args()
    if args.ico:
        with open(args.ico, "wb") as f:
            f.write(build_ico_bytes())
    if args.syso:
        write_launcher_syso(args.syso)
