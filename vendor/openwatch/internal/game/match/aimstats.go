// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"

	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/guidname"
)

// writeAimStats logs each player's aim statistics (package aimstat) and writes them to <InputsDir>/<match>-aimstats.json beside
// the input recording (<match>-aimstats-2.json and on for later matches of the same id: a restart in place). It only reports: a
// "review" line is for a person to read, nothing is kicked or changed. Written once, when the last human leaves or a restart
// retires the match.
func (m *Match) writeAimStats() {
	if m.aimWritten || m.combat == nil {
		return
	}
	all := m.combat.AimSummaries()
	if len(all) == 0 {
		return
	}
	m.aimWritten = true
	for i := range all {
		all[i].Range = m.maps.ModeGUID == guidname.ModePracticeRange
	}
	for _, s := range all {
		m.logf("%s", s.Line())
	}
	if m.deps != nil && m.deps.AimReport != nil {
		m.deps.AimReport(m.recordingName(), all)
	}
	if m.deps == nil || m.deps.InputsDir == "" || os.Getenv("OW174_INPUT_RECORD") == "off" {
		return
	}
	path := aimStatsPath(m.deps.InputsDir, m.recordingName())
	if err := aimstat.Write(path, m.recordingName(), all); err != nil {
		m.logf("aim statistics: %v", err)
		return
	}
	m.logf("aim statistics: %s", path)
}

// aimStatsPath is the first of <dir>/<name>-aimstats.json, -aimstats-2.json, ... that does not exist: a restart in place keeps
// the id, and the match it replaced (Retire) wrote its file first, which stays.
func aimStatsPath(dir, name string) string {
	path := filepath.Join(dir, name+"-aimstats.json")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); err != nil {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-aimstats-%d.json", name, n))
	}
}
