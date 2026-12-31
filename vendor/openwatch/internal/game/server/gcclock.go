// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owgcclock

package server

import _ "unsafe" // go:linkname

// The runtime has no setting for what gcPacer.byClock needs. The linker takes this name only with -checklinkname=0, so the build of the
// server (tools/build.py, docker/Dockerfile) gives the tag and the flag together. A Go version without the variable fails the link.
//
//go:linkname forcegcperiod runtime.forcegcperiod
var forcegcperiod int64

func init() { gcPeriod = &forcegcperiod }
