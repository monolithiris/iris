// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroes

// Pools is a body's health, armour and shields.
type Pools [3]float64

// RoleNumber is the m_roleQueueRole of a hero's role ("Damage", "Tank" or "Support"); 0 for any other.
func RoleNumber(role string) int {
	switch role {
	case "Damage":
		return 1
	case "Tank":
		return 2
	case "Support":
		return 3
	}
	return 0
}
