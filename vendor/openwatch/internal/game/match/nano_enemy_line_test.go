// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/script/nodes"
)

// Catches (players 2026-12-23: "sometimes you don't hear the enemy Ana's nano"): in the live logs 5 of 29 Nano Boosts had no line for
// the enemies, 4 of them with a D.Va on Ana's team. The line (stimulus 0x5F7) is drawn by the gender of the boosted body's voice, and
// D.Va's mech, an entity of its own, had none.
func TestANanoBoostOnDVasMechHasItsLineForTheEnemies(t *testing.T) {
	t.Parallel()
	const enemyLine = 0x0EE00000000005F7
	s, a, _ := mechVersus(t, tankHero)
	m := s.a.m
	ana, ok := m.deps.Heroes.Get(heroNamed(t, "Ana"))
	if !ok {
		t.Fatal("no Ana")
	}
	mech := a.driven().pet
	for name, subject := range map[string]uint32{"the pilot": a.body, "the mech": mech.ID} {
		ask := comms.Ask{Speaker: 1, Body: ana.Body, Team: 0, Stimulus: enemyLine, Subject: m.heroOf(subject), SubjectGender: m.genderOf(subject)}
		if _, said := comms.NewVoice(m.deps.Comms, nil).Say(ask); !said {
			t.Errorf("%s (gender %d): Ana says no line for the enemies", name, ask.SubjectGender)
		}
	}
}

// Catches: the same line said by Echo as a copy of Ana, an entity of its own whose lines go through madeSpeak.
func TestEchosCopyOfAnaHasTheLineForTheEnemies(t *testing.T) {
	t.Parallel()
	const enemyLine = 0x0EE00000000005F7
	x := dkNew(t, "Echo", "Ana")
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.2)
	yaw, pitch := x.aim(x.foe)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	if x.me.driven() == nil {
		t.Fatal("Echo drives no copy of Ana")
	}
	if _, said := x.a.m.madeSpeak(x.me.driven().pet, nodes.Speech{Stimulus: enemyLine, Subject: x.ally.body}); !said {
		t.Error("Echo as Ana says no line for the enemies")
	}
}
