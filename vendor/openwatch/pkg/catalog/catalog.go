// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package catalog is the part of OpenWatch's content catalog that programs outside OpenWatch use: the events a
// profile can switch on.
package catalog

import "openwatch/internal/catalog"

type (
	EventDef    = catalog.EventDef
	EventPreset = catalog.EventPreset
)

// EventPresets are the events a profile can switch on by name.
var EventPresets = catalog.EventPresets
