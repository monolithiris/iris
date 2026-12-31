// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// The instance byte of 20300 +0x78 answers as the client does: 9 is RANKED (5), 1 is neither; unknown is
// false. The end sequence (180A n15) adds the competitive page only on RANKED.
func TestTheInstanceTypeFollowsTheMatch(t *testing.T) {
	ask := func(w *BaseWorld, kind int) expr.Value {
		return w.Native(expr.Config{"$": InstanceTypeClass, "m_instanceOfType": kind}, nil)
	}
	ranked := &BaseWorld{Instance: func() int { return 9 }}
	unranked := &BaseWorld{Instance: func() int { return 1 }}
	for _, c := range []struct {
		w    *BaseWorld
		kind int
		want bool
	}{{ranked, 5, true}, {ranked, 6, false}, {unranked, 5, false}, {&BaseWorld{}, 5, false}} {
		if got := ask(c.w, c.kind); got != c.want {
			t.Errorf("instance %v, type %d: %v, want %v", c.w.Instance != nil, c.kind, got, c.want)
		}
	}
}
