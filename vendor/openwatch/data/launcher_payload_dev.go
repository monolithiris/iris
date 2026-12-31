// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows && owclient && !owportable

package data

// LauncherDLL carries an embedded DLL only in portable (-tags owportable) builds.
var LauncherDLL []byte

// LauncherLicense provides the OpenWatch Snapshot License, warranty, and trademark notice in development builds.
var LauncherLicense = `OpenWatch - Copyright (C) 2026 OpenWatch Team (TripleFault, Logo2K, glorp, LeSqueed, Arend, Boi, Bogu, coolekuh, ecksdee, Xref, JessicaBoom, Snappy, WorldMapperusV, and contributors)

License: OpenWatch Snapshot License, Version 1.0 (LicenseRef-OpenWatch-Snapshot-1.0, source-available non-commercial). See LICENSE, NOTICE, and LICENSES/ in the repository for full terms and third-party upstream notices.

Disclaimer: Provided AS IS, WITHOUT WARRANTY OF ANY KIND. Public servers must offer Corresponding Source free of charge and follow the non-commercial terms in LICENSE Sections 2 and 3.

Non-Affiliation: Independent compatibility project. Not affiliated with, endorsed by, or connected to Blizzard Entertainment, Inc. All original Overwatch designs, names, logos, and artwork belong to Blizzard Entertainment, Inc.`
