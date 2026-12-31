// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows && owclient && owportable

package data

import _ "embed"

//go:embed launcherpayload/openwatch.dll
var LauncherDLL []byte

//go:embed launcherpayload/LICENSE.txt
var LauncherLicense string
