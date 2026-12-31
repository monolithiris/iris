// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"os"
	"strconv"
	"strings"
)

// droppedVars are the variables OW_BISECT_DROP_VARS names (hex ids, comma separated, e.g. "31BE,31C3,32A0"): a frame sends
// none of their values, as if they had no wire form (the client keeps its own). A live-bisect aid only: unset, nothing changes.
var droppedVars = parseDroppedVars(os.Getenv("OW_BISECT_DROP_VARS"))

func parseDroppedVars(s string) map[int]bool {
	out := map[int]bool{}
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimPrefix(strings.TrimSpace(f), "0x")
		if id, err := strconv.ParseUint(f, 16, 32); err == nil && f != "" {
			out[int(id)] = true
		}
	}
	return out
}

// DroppedVar reports whether OW_BISECT_DROP_VARS names the variable.
func DroppedVar(id int) bool { return droppedVars[id] }
