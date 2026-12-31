// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"io"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/logx"
)

// Catches: a made body that takes a knockback told nothing, so a made Assassin never lets go of her victim. The made
// Assassin's body graph 0x1460 forwards 0x83A to its controller (rid 28 -> SendGameMessage to GetEntityController), whose
// 0x1158 (rid 75) leaves the pin's attack state 2 for 3; the AI-player route had its own hook (match ReactToKnockback) and
// the made body none. A push of no impulse tells nothing.
func TestAMadeBodyPushedIsToldItWasKnocked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		push Vec
		told bool
	}{{"a push", Vec{0, 0, 9}, true}, {"no impulse", Vec{}, false}} {
		var heard []uint64
		comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x60})
		comp.Mirror = func(message uint64) *runtime.Component {
			heard = append(heard, message)
			return nil
		}
		script := &driver.BodyScript{Comp: comp}
		ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
		made := Target{Entity: 0x60, Team: 1, Pet: true, PetScript: func() *driver.BodyScript { return script },
			Mover: ms.New([3]float64{}, 0, nil, mover.DefaultData(), 0)}
		c := &Combat{cfg: Config{Log: logx.New(io.Discard)}, vitals: map[uint32]*Vitals{}}
		c.push(made, nil, "test", func(Target, Vec) (Vec, bool) { return tc.push, true })
		got := len(heard) == 1 && heard[0] == knockedMessage
		if got != tc.told || (!tc.told && len(heard) != 0) {
			t.Errorf("%s: the made body heard %#x, want the knock %v", tc.name, heard, tc.told)
		}
	}
}
