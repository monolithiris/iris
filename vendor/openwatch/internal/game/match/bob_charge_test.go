// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
)

// bobOf is B.O.B. (003:25C3), the entity Ashe's ultimate makes; nil before it stands.
func bobOf(s *scene) *entities.Entity {
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x25C3 {
			return e
		}
	}
	return nil
}

// bobScene is Ashe 30 m from her spawn with an enemy 8 m ahead, her ultimate pressed; it answers B.O.B.'s place just after
// the press, his place and the enemy's health lost after seconds, and whether he is a body with a mover.
func bobScene(t *testing.T, seconds float64) (made, at [3]float64, lost float64, body bool) {
	t.Helper()
	var ashe uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Ashe" {
			ashe = h.GUID
		}
	}
	s, a, foe := pair(t, ashe, [3]float64{0, 0, 8})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	s.drive(0.1, actor{a, steady(input{buttons: btnUltimate})}, actor{foe, steady(input{})})
	bob := bobOf(s)
	if bob == nil {
		t.Fatalf("no B.O.B. 0.1 s after Ashe's ultimate")
	}
	made = [3]float64{bob.Position.X, bob.Position.Y, bob.Position.Z}
	s.drive(seconds, actor{a, steady(input{})}, actor{foe, steady(input{})})
	at = [3]float64{bob.Position.X, bob.Position.Y, bob.Position.Z}
	return made, at, before - healthOf(s, foe), bob.Body && bob.Mover() != nil
}

// Catches: B.O.B. standing where he was made. He is the body of an NPC hero record (003:25C3, hero 0x21D "Bob", npc), made by
// Ashe's ultimate graph; a made NPC body that is a plain entity has no mover, so his own graph's movement (0x1537 n195
// "Change movement" velocity forward x 10, n9 the charge's mods) never moves him.
func TestBobIsABodyWithAMoverAndIsThrownForward(t *testing.T) {
	t.Parallel()
	made, at, _, body := bobScene(t, 1)
	if !body {
		t.Fatalf("B.O.B. is made without a body mover")
	}
	if d := at[2] - made[2]; d < 1 {
		t.Fatalf("B.O.B. moved %.2f m along +z in 1 s (from %v to %v): want the throw forward", d, made, at)
	}
}

// Catches: B.O.B.'s charge never moving him (his place held from his make frame ends it as stuck). B.O.B.'s charge hitting an enemy 8 m ahead (0x1537 n9 charge mods, the pawn state n179 STUStatescriptStateAIForceThrottleAccel under it, the hit
// chain 14FD on 251C -> 2533 -> 1502 n21 PlayScript 150F). Open: the charge mods only scale the ground acceleration (index 1
// x0.7, 4 x0.4), so the forward throttle comes from his AI controller 25CB (graph 0x153A) through the pawn state, and the
// server has no controller->pawn throttle for a made pet (the training bots' AIEngine drives only their ECAEE401 moves).
func TestBobChargesAndHitsAnEnemyAhead(t *testing.T) {

	t.Parallel()
	made, at, lost, _ := bobScene(t, 4)
	if lost <= 0 {
		t.Fatalf("B.O.B. went from %v to %v and the enemy 8 m ahead lost %.0f: want his charge to hit it", made, at, lost)
	}
}

// Catches: a body pet left out of the bodies a player's body meets. The client's physics world has B.O.B. as a character: its
// Ashe met the B.O.B. made beside her (move flag 0x20000, pushed 1.5 cm) while the server's met nothing, five move_mismatch
// rows a cast (kit sweeps 2026-11-13/14). He is in her obstacles where her client poses him, of her soft group.
func TestBobIsAnObstacleOfHisTeamsBodiesWhereTheirClientPosesHim(t *testing.T) {
	t.Parallel()
	var ashe uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Ashe" {
			ashe = h.GUID
		}
	}
	s, a, foe := pair(t, ashe, [3]float64{0, 0, 8})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{foe, steady(input{})})
	s.drive(0.1, actor{a, steady(input{buttons: btnUltimate})}, actor{foe, steady(input{})})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	bob := bobOf(s)
	if bob == nil {
		t.Fatal("no B.O.B. after Ashe's ultimate")
	}
	for range 3 { // the records of him each client's ring gets (petMovements): the rig sends none itself
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		s.a.m.RemoteMovements(a)
		s.a.m.RemoteMovements(foe)
	}
	command := commands.Command{Frame: uint32(s.a.m.tick), Subframe: commands.NoSubframe}
	for _, who := range []*Player{a, foe} {
		found := false
		for _, o := range s.a.m.obstaclesFor(who, command) {
			if o.Entity == bob.ID {
				found = true
				if o.Friendly != (who == a) {
					t.Errorf("B.O.B. friendly %v to %s, want %v", o.Friendly, who.name, who == a)
				}
			}
		}
		if !found {
			t.Errorf("B.O.B. is not among %s's obstacles", who.name)
		}
	}
}
