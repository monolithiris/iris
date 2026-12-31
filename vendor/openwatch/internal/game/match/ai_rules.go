// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
)

// aiRules are what an AI controller's data asks of its pawn's way (nav.Rules): the drop and jump heights the movement aspects give
// (driver.Leaps over the lists: the controller's graphs', then the pawn's), and the way's path constraints the engine has on
// (driver.AIEngine.PathConstraints), each centre placed where it is now; a constraint whose centre names nothing placed is left out.
// What the search makes of them is INFERRED (nav/rules.go: no client code for any of the classes).
func (m *Match) aiRules(engine *driver.AIEngine, aspects ...*driver.Aspects) *nav.Rules {
	down, up := driver.Leaps(aspects...)
	rules := &nav.Rules{Leaps: nav.Leaps{Down: float32(down), Up: float32(up)}}
	if engine == nil {
		return rules
	}
	for _, c := range engine.PathConstraints() {
		center, _, ok := m.resolveCenter(c.Center)
		if !ok {
			continue
		}
		rules.Constraints = append(rules.Constraints, nav.Constraint{
			Center: f32x3(center), Radius: float32(c.Radius), Height: float32(c.Height),
			MinExtra: float32(c.MinExtra), MaxExtra: float32(c.MaxExtra), RejectInside: c.Reject,
		})
	}
	return rules
}
