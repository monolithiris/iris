// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import "slices"

// ReportsKept is how many match reports a profile remembers (Profile.Reported).
const ReportsKept = 32

// HasReported reports whether the profile took the match report of this key.
func (p *Profile) HasReported(key string) bool { return slices.Contains(p.Reported, key) }

// NoteReported keeps that the profile took the match report of this key, forgetting the oldest beyond ReportsKept.
func (p *Profile) NoteReported(key string) {
	if p.HasReported(key) {
		return
	}
	p.Reported = append(p.Reported, key)
	if over := len(p.Reported) - ReportsKept; over > 0 {
		p.Reported = slices.Delete(p.Reported, 0, over)
	}
}
