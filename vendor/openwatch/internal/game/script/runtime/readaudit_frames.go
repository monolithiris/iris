// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	goruntime "runtime"
	"strings"
)

func runtimeCallers(skip int, pcs []uintptr) int { return goruntime.Callers(skip, pcs) }

func framesOf(pcs []uintptr) []string {
	var out []string
	frames := goruntime.CallersFrames(pcs)
	for {
		f, more := frames.Next()
		if !strings.Contains(f.File, "/script/runtime/") {
			out = append(out, fmt.Sprintf("%s:%d", f.File[strings.LastIndex(f.File, "/internal/")+1:], f.Line))
		}
		if !more {
			break
		}
	}
	return out
}
