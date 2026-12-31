// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package guidname

// IsPracticeRange recognizes the training queue and the Workshop mode on the same map.
func IsPracticeRange(mapGUID, modeGUID uint64) bool {
	return modeGUID == ModePracticeRange || (mapGUID == MapPracticeRange && modeGUID == ModeRecorded)
}
