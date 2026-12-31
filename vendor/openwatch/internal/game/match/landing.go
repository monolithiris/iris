// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// landing makes the entity a volley's projectile leaves where it ended (combat.Config.Landing): a made entity of the landing's
// definition, at the end, facing the way the projectile flew, which runs the graph its landing spec names besides its own. On a
// wall (normal not zero) it stands on the wall: its up along the normal, its facing the flight's way flattened onto the wall
// (entities.Entity.Rotation), as a mine thrown onto a wall is seen standing out from it in the game. After
// commit c6a7e5c6 (match/projectile_landing.go landedOn), whose callers passed no normal; HYPOTHESIS
// (gap-projectile-confirmation): the client's own frame of the landed entity is the hit's normal and the flight's way.
// After commit c6a7e5c6 (match/projectile_landing.go). HYPOTHESIS (gap-projectile-confirmation) for the place and facing: the
// client's landing record is not decoded;
// refuted by a live mine or turret standing elsewhere than where its projectile ended.
//
// On a map object (on, the payload cart) the entity is made its child and rides it (nodes.Making.Parent, entities.Set.Adopt): the
// client keeps a projectile that ends on such an object in its frame, and the landing entity
// stands where the projectile did. HYPOTHESIS (gap-projectile-confirmation): the stock server parents the landing entity the same
// way; refuted by a stock barrier or turret on the moving cart that the cart leaves behind.
func (m *Match) landing(maker uint32, landed projectiles.Landing, at, direction, normal [3]float64, on uint32) {
	if m.deps.Settings.NoMadeEntities {
		return
	}
	var script *graph.Graph
	if landed.Script != graph.NoGraph {
		script = m.deps.Graphs.Graph(landed.Script)
	}
	made, ok := m.madeSet().MakeEntity(nodes.Making{
		Maker: maker, Definition: landed.Definition, Script: script,
		Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2]},
		Facing:   expr.Vec3{X: direction[0], Y: direction[1], Z: direction[2]}, HasFacing: true,
		Up: expr.Vec3{X: normal[0], Y: normal[1], Z: normal[2]}, HasUp: normal != [3]float64{},
		Parent: m.rideable(on), NoClobber: landed.NoClobber,
	})
	if !ok || made == 0 {
		return
	}
	// The maker is told the entity its volley left (message.made_entity): Orisa's 0x0BD7 n18 -> n28 -> n29 keeps her barrier in
	// #9726 (entity scope, synced), whose pools n30 hands her HUD 0x2154; with no message the HUD had no barrier (live
	// 2026-11-03). No graph sends it to a volley's maker and the client holds no such message id: it is the server's to send.
	// HYPOTHESIS: the stock server sends it for every landing entity, after the make; refuted by a stock Orisa frame whose #9726
	// stays null while her barrier stands.
	if m.deps.Names != nil {
		message, param := m.deps.Names.MadeEntity()
		m.deliver(maker, message, &runtime.Params{ByID: map[int]expr.Value{param: expr.Entity{ID: made}}}, made)
	}
}
