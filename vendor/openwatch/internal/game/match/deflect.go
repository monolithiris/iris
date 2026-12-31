// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/combat"

// Deflects implements combat.Deflector: while the script of the body under the controls has deflect boxes up, a barrier's
// say, it
// turns away what flies into them when the box's state's filter takes the projectile's entity definition (by its target tags).
// The boxes are in the body's own space (x right, y up, z where it looks) at its eyes; the barrier follows the crosshair. The
// box that took it says whether it is sent back (ReflectAim). A box takes nothing the map hides from the eye (the stock sight cast
// with the state's m_lineOfSightFilter, combat.DeflectSight).
func (p *Player) Deflects(from, to combat.Vec, projectile uint64) (float64, bool) {
	mv, script := p.steered()
	if mv == nil || script == nil || p.gone {
		return 0, false
	}
	boxes := script.DeflectBoxes()
	if len(boxes) == 0 {
		return 0, false
	}
	var tags []uint64
	if projectile != 0 && p.m != nil {
		tags = p.m.tagsOf(projectile)
	}
	at := mv.Position
	eye := combat.Vec{at[0], at[1] + eyeHeightOf(mv), at[2]}
	var sight combat.DeflectSight
	if p.m != nil {
		sight = combat.DeflectSight{World: p.m.combatCollision(), Category: p.m.deps.castCategory}
	}
	box, share, ok := combat.DeflectBoxInSight(eye, combat.Aim(mv.Yaw, mv.Pitch), boxes, tags, from, to, sight)
	if ok {
		p.deflectReflects, p.deflectTags = box.Reflects, tags
	}
	return share, ok
}

var (
	_ combat.Reflector       = (*Player)(nil)
	_ combat.DeflectNotifier = (*Player)(nil)
)

// DeflectedShot implements combat.DeflectNotifier: the Deflect state raises its event (the graph's reaction follows).
func (p *Player) DeflectedShot(amount float64, instigator uint32) {
	if _, script := p.steered(); script != nil {
		script.Deflected(amount, instigator, p.deflectTags)
	}
}

// ReflectAim implements combat.Reflector: the Deflect state whose box took the shot sends it back along the aim when its data
// says so (no destroy flag, nodes.DeflectBox.Reflects); the others remove it.
func (p *Player) ReflectAim() (combat.Vec, bool) {
	if !p.deflectReflects {
		return combat.Vec{}, false
	}
	mv, _ := p.steered()
	return combat.Aim(mv.Yaw, mv.Pitch), true
}
