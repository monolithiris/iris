// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "openwatch/internal/game/script/nodes"

// Phasing is STUStatescriptStatePhaseOut: while one is on in an entity's statescript, the entity is out of what others
// do to it. Its m_type is ENEMY 0, out of reach of
// its enemies, or ENEMY_AND_FRIENDLY 1, of everyone. DATA: 73 PhaseOut nodes in 57 graphs, m_type 1 in 17 (Recall 0x001A
// n3, Fade 0x0F7C n1, Freezethaw 0x1A5A n35 and n178), 0 or absent in 56 (Wraith Form 0x0020 n1, Shadow Step 0x00F2 n63
// and n84). CODE: the class has client code (PC, its own slots 23, 24, 42, 43: the begin links
// the state into its entity's list of such states and the end unlinks it, shared with 16 other status classes such as
// StateInvisible), so the client keeps the entity's on PhaseOut states; the reader of that list that applies m_type is not
// found (not checked further). The entity variable IsPhased (#530) is set by Stacks inside the PhaseOut states of the same
// graphs (0x0020 n1 holds n7), and Cryo-Freeze (0x05FE n76) has a PhaseOut with no IsPhased write. The reading is
// nodes.PhasedOut: a PhaseOut on, of its type, or IsPhased true as type 0. INFERRED from the names: the server decides the
// hits (no client damage code), and the enum's values say who is kept out.

// phased says a PhaseOut state (or IsPhased) is on for the target: its enemies' shots, packages and blasts leave it out.
func (c *Combat) phased(t Target) bool {
	phased, _ := nodes.PhasedOut(c.targetComponent(t), c.cfg.Names)
	return phased
}

// phasedFromAllies says a PhaseOut state of m_type ENEMY_AND_FRIENDLY is on for the target: its allies' heals and blasts
// leave it out too.
func (c *Combat) phasedFromAllies(t Target) bool {
	_, all := nodes.PhasedOut(c.targetComponent(t), c.cfg.Names)
	return all
}

// phasedTo says a phased target is out of a shooter's reach for help as for harm: an enemy's always, an ally's only under a
// Phase Out of type 1 (Meteor Strike 0x0C51 n161: ENEMY_AND_FRIENDLY).
func (c *Combat) phasedTo(t Target, ally bool) bool {
	phased, fromAllies := nodes.PhasedOut(c.targetComponent(t), c.cfg.Names)
	return phased && (!ally || fromAllies)
}

// phasedFrom says a phased target refuses a strike from another than itself: the shots and the packages of another body
// (damage). A strike of a made entity's master (Target.Master) still lands: Ashe's Dynamite is phased out from everyone 0.4 s
// after the throw (0x1537 n93 -> n94, type 1), and her shot still sets it off (0x1502 n28, s.TestAshesShotDetonatesHerDynamite).
// INFERRED: that the owner is let through. A body's own strike on itself lands under a Phase Out of m_type ENEMY (Wraith
// Form) and not under one of ENEMY_AND_FRIENDLY, out of everyone's reach: Recall (0x1A n3) keeps Tracer's own Pulse Bomb off
// her (user, who knows the live game, 2026-12-07: Tracers died to their own bomb while Recalling). A kill volume's death is
// a kill outright (worldDamage), which no Phase Out refuses.
func (c *Combat) phasedFrom(shooter Combatant, t Target) bool {
	if shooter == nil || ownsMade(t, shooter) {
		return false
	}
	if sameShooter(t, shooter) {
		return c.phasedFromAllies(t)
	}
	return c.phased(t)
}

// RoomAnswerer is a combatant whose body's statescript runs the mode's body script (0xC8E in every mode that has one), which
// answers its team's room's message 0x723: n30 -> n40 begins the PhaseOut n33 (m_type ENEMY) while the room holds #9014, and
// n35 heals. The PhaseOut is the data's keeping of enemies' strikes off a body in its own room (phased).
type RoomAnswerer interface{ AnswersRoom() bool }

// inServedRoom says the target stands in a spawn room that serves its team now (Config.Sheltered).
func (c *Combat) inServedRoom(t Target) bool {
	return c.cfg.Sheltered != nil && t.Team >= 0 && c.cfg.Sheltered(t.Team, t.Feet)
}

// sheltered says the spawn room the target stands in keeps the striker's damage and push off it (heals still land): the
// strike of nobody (a map object's), of the body itself (a Helix Rocket's share and its self-knockback) or of an ally; and
// every strike on a body whose statescript does not answer the room (RoomAnswerer: a pet, a training bot, a body with no
// mode body script), the stand-in for the PhaseOut it does not run, as stepSpawnRooms heals such a body by hand. An enemy's
// strike on a body that answers the room is the data's PhaseOut's (phasedFrom), on while 0xC8E holds it, not this rule's.
// INFERRED (user, who knows the live game, 2026-11-07: "people inside the healing area are also intangible to damage. They
// also don't get impacted by their own damage, and as such also don't get knock back from their own abilities like soldiers
// helix rocket while in this area"): the server reads PhaseOut as refusing only another's strike (phasedFrom; the client's
// reader of the state list that applies m_type is not found), and no other graph or client reader holds the rest: 0xC8E n30
// on 0x723 also stacks 0x204F (n34), read by scoring, bot behaviour and Capture the Flag's 0xDAA n38 speed change, never by
// a damage path; the room byte (component 74 +0xf6) is read (STUConfigVarGetHeroSelectCanSelectHero, hero
// select only), and (the component's own copy and apply) and nowhere in the damage or impulse code.
// Refuted by a retail recording of a body in its own room losing health to its own hit or moved by its own rocket.
func (c *Combat) sheltered(striker Combatant, t Target) bool {
	if !c.inServedRoom(t) {
		return false
	}
	if striker == nil || sameShooter(t, striker) || c.allied(striker, t) {
		return true
	}
	answers, ok := t.Player.(RoomAnswerer)
	return t.Pet || t.Bot != nil || !ok || !answers.AnswersRoom()
}

// ownsMade reports whether the shooter owns the target.
func ownsMade(t Target, shooter Combatant) bool {
	return t.Master != 0 && (t.Master == shooter.PlayerEntity() || t.Master == shooter.Body())
}
