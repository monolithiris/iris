// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only root file parser: maps named manifest files to their MD5 content keys.

package casc

import (
	"encoding/hex"
	"strings"
)

type rootFile struct {
	lines []string
}

// RootManifest is the shared content manifest name.
const RootManifest = "Win_SPWin_RDEV_EExt.cmf"

// rootGraph is the shared resource graph name.
const rootGraph = "Win_SPWin_RDEV_EExt.trg"

// textManifest returns the localized text manifest name for language (e.g. "enUS").
func textManifest(language string) string { return "Win_SPWin_RDEV_L" + language + "_text_EExt.cmf" }

func parseRoot(raw []byte) *rootFile { return &rootFile{lines: strings.Split(string(raw), "\r\n")} }

// find returns the line index and MD5 content key of the entry whose path ends in /name.
func (r *rootFile) find(name string) (int, [16]byte, bool) {
	for i, l := range r.lines {
		fields := strings.Split(l, "|")
		if len(fields) < 2 || !strings.HasSuffix(fields[0], "/"+name) {
			continue
		}
		b, err := hex.DecodeString(fields[1])
		if err != nil || len(b) != 16 {
			return 0, [16]byte{}, false
		}
		return i, [16]byte(b), true
	}
	return 0, [16]byte{}, false
}
