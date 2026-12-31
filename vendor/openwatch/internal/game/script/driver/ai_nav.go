// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The navigation facts an AI controller's graphs ask, answered from the map's navigation (nav.Grid) and the AI engines.
//
// None of these classes has client code: each is in no PC and the console registers no runtime record for it
// (expr.NoRecordClasses; the static analysis absence rows of the unit AI specification, B2), so only the game's server answered them
// and every reading here is INFERRED from the class's name, its fields and the graphs that ask:
//
// - STUConfigVarAICantBeClassifiedToPathArea {m_bodyEntity} -> bool: the body stands in no walkable voxel (the client's
// locate, nav.Grid.Locate, finds none). The AI's unstick behaviour 0x0C83 n17 adds to its count #9211 while it holds.
// - STUConfigVarAITestNoPathStuckOnSmallIsland {m_pathFrom, m_pathTo, m_maxIslandNodeSize} -> bool: the walkable voxel at
// m_pathFrom is on an island of at most m_maxIslandNodeSize nodes (nav.Island) and m_pathTo is not on it (no way leads
// there; no m_pathTo, no way). 0x0C83 n17 asks it with 12 and the squad destination, else the shared target #1650, else
// the closest AI target, else STUConfigVarGetAIDestination.
// - STUConfigVarAIFindDirectionToMainPathIsland {m_controllerEntity, m_distanceIncrement, m_maxDistance} -> an enum: the way,
// from the controller's pawn and its facing, to the nearest ground of the main island: 1 forward, 2 forward-left, 3
// forward-right, 4 left, 5 right, 6 back-left, 7 back-right, 8 back, 0 none found. 0x0C83 n6 (with 1 and 4) presses
// FORWARD for 0 and 1, FORWARD with LEFT for 2, FORWARD with RIGHT for 3, LEFT (9) for 4, RIGHT (10) for 5, BACK (8) with
// LEFT for 6, BACK with RIGHT for 7, BACK for 8: the enum's order is read from those presses. The look goes out
// m_distanceIncrement metres at a time to m_maxDistance, at each distance the eight ways in the enum's order, each taking
// the walkable voxel of the column there nearest the height (nav.Grid.ColumnIsland).
// - STUConfigVarGetAIDestination {m_entity} -> a point: the place the controller's move goes to (AIEngine.Destination); no
// value with no move on.
// - STUConfigVarAIHasSquadDestination {m_entity} -> bool and STUConfigVarGetAISquadDestination {m_entity} -> a point:
// Control fillers get the round's live point from a host that supplies the match objective.
// - STUConfigVarGetAIPathDestinationPos {m_botBody} -> a point: the end of the way the AI that plays the body found for its
// move (AIEngine.PathDestination); no value with none. The Trooper's 0x102F n53 stacks its own into #12130; n177..n184
// centre envelopes on another body's; the Nulltrooper's 0x0D8F n49 reserves a sphere of 2.2 m there.
// - STUConfigVarGetTacticalVolumeID {m_position} -> an int: the id (m_id, its index) of the map's tactical volume the point is
// in, by the client's lookup (nav.Grid.TacticalVolumeAt: PC after the normalization, as
// STUConfigVarGetClosestMainIslandSurface asks it); no value for a point in none. The lookup is the client's; that this class
// answers with it, and no value for none, is INFERRED. 0x0C0E n10's
// condition and 0xD43 n10's ask it of a point; the flow graphs 0x0D28 n110, 0x100B n88, 0x197B n67 turn m_toVolumeID by it.
// - STUConfigVarGetTacticalVolumeCentroid {m_volumeID} -> a point: the volume's centroid as the data holds it (STUAITacticalVolume
// +0x30); no value for an id the map has no volume of (0x0C0E n10, 0x0D43 n22). INFERRED as the class above.
const (
	PathAreaClass         = "STUConfigVarAICantBeClassifiedToPathArea"
	SmallIslandClass      = "STUConfigVarAITestNoPathStuckOnSmallIsland"
	MainIslandWayClass    = "STUConfigVarAIFindDirectionToMainPathIsland"
	DestinationClass      = "STUConfigVarGetAIDestination"
	HasSquadDestClass     = "STUConfigVarAIHasSquadDestination"
	SquadDestinationClass = "STUConfigVarGetAISquadDestination"
	squadPayloadClass     = "STUConfigVarGetAISquadPayload"
	strategicGoalClass    = "STUConfigVarGetCurrentStrategicGoal"
	squadCapPointClass    = "STUConfigVarGetAISquadCapPoint"
	capPointTeamClass     = "STUConfigVarGetCapPointOwningTeam"
	capPointAttackedClass = "STUConfigVarIsCapPointUnderAttack"
	onCapPointClass       = "STUConfigVarIsEntityOnCapPoint"
	PathDestinationClass  = "STUConfigVarGetAIPathDestinationPos"
	TacticalVolumeIDClass = "STUConfigVarGetTacticalVolumeID"
	TacticalCentroidClass = "STUConfigVarGetTacticalVolumeCentroid"
)

// AINavigation is what a world answers the navigation facts from: the map's navigation and the match's AI controllers.
type AINavigation interface {
	// Navigation is the map's navigation; nil when none is loaded.
	Navigation() *nav.Grid
	// AIOf is the AI engine of an AI controller, or of the controller that plays a body, and the body it plays; false for
	// an entity that is neither.
	AIOf(entity uint32) (engine *AIEngine, pawn uint32, ok bool)
	// Stand is where an entity stands (its feet) and its yaw (radians about +Y, forward (sin, 0, cos)); false for one it does
	// not know.
	Stand(entity uint32) (expr.Vec3, float64, bool)
}

// AINavigationCuts is an AINavigation whose walkable set is cut now (nav.Grid.IslandsAround): the parts the doors that stand shut
// and the breakables that stand take out of it. The island facts are answered on the set as it is cut.
type AINavigationCuts interface {
	// Cuts are the boxes the walkable set has taken out of it now.
	Cuts() []nav.Box
}

// AIControlObjective is the round point of a Control bot's team.
type AIControlObjective struct {
	Point       uint32
	Center      expr.Vec3
	Team        int
	UnderAttack bool
}

// AINavigationControl supplies Control facts to the hero AI's strategic graphs.
type AINavigationControl interface {
	ControlObjective(controller uint32) (AIControlObjective, bool)
	OnControlPoint(point, body uint32) bool
}

// AINavigationPayload supplies the active payload to an Escort defender's graphs.
type AINavigationPayload interface {
	SquadPayload(controller uint32) (uint32, bool)
}

// islandsOf are n's islands: under its cuts when it has them.
func islandsOf(n AINavigation, grid *nav.Grid) *nav.Islands {
	if c, ok := n.(AINavigationCuts); ok {
		return grid.IslandsAround(c.Cuts())
	}
	return grid.IslandsAround(nil)
}

// mainIslandWays are the ways of the enum of MainIslandWayClass, 1 to 8, as (forward, right) parts.
var mainIslandWays = [8][2]float64{
	{1, 0}, {math.Sqrt2 / 2, -math.Sqrt2 / 2}, {math.Sqrt2 / 2, math.Sqrt2 / 2}, {0, -1}, {0, 1},
	{-math.Sqrt2 / 2, -math.Sqrt2 / 2}, {-math.Sqrt2 / 2, math.Sqrt2 / 2}, {-1, 0},
}

// NavigationAnswer is the answer of a navigation class from n; false for a class that is not one, or no answer to give
// (no navigation, or an entity n does not know): the class then has no value, as before.
func NavigationAnswer(class string, cfg expr.Config, instance *runtime.Instance, n AINavigation) (expr.Value, bool) {
	if n == nil || instance == nil {
		return nil, false
	}
	entity := func(field string) uint32 { return expr.ToEntity(instance.Evaluate(cfg[field], nil)) }
	switch class {
	case squadPayloadClass:
		if host, ok := n.(AINavigationPayload); ok {
			if payload, active := host.SquadPayload(entity("m_entity")); active {
				return expr.Entity{ID: payload}, true
			}
			return nil, true
		}
	case HasSquadDestClass, SquadDestinationClass, strategicGoalClass, squadCapPointClass, capPointTeamClass, capPointAttackedClass, onCapPointClass:
		host, control := n.(AINavigationControl)
		if !control {
			return noControlObjective(class)
		}
		if class == strategicGoalClass {
			return 4, true // 0x0456 n3 and 0x0BA7 n1 compare STUConfigVarAITeamGoal m_goal 4.
		}
		controller := instance.Comp.Entity
		if who := entity("m_entity"); expr.ValidEntity(who) {
			controller = who
		}
		objective, active := host.ControlObjective(controller)
		if !active {
			return noControlObjective(class)
		}
		switch class {
		case HasSquadDestClass:
			return true, true
		case SquadDestinationClass:
			return objective.Center, true
		case squadCapPointClass:
			return expr.Entity{ID: objective.Point}, true
		}
		if entity("m_capPointEntity") != objective.Point {
			return nil, false
		}
		switch class {
		case capPointTeamClass:
			return objective.Team, true
		case capPointAttackedClass:
			return objective.UnderAttack, true
		case onCapPointClass:
			return host.OnControlPoint(objective.Point, entity("m_candidateEntity")), true
		}
	case DestinationClass:
		if e, _, ok := n.AIOf(entity("m_entity")); ok {
			if at, held := e.Destination(); held {
				return at, true
			}
			return nil, true
		}
	case PathDestinationClass:
		if e, _, ok := n.AIOf(entity("m_botBody")); ok {
			if at, held := e.PathDestination(); held {
				return at, true
			}
			return nil, true
		}
	case PathAreaClass:
		grid := n.Navigation()
		at, _, ok := n.Stand(entity("m_bodyEntity"))
		if grid == nil || !ok {
			return nil, false
		}
		_, located := grid.Locate(point32(at))
		return !located, true
	case SmallIslandClass:
		grid := n.Navigation()
		from, ok := instance.Evaluate(cfg["m_pathFrom"], nil).(expr.Vec3)
		if grid == nil || !ok {
			return nil, false
		}
		islands := islandsOf(n, grid)
		island, on := islands.IslandOf(point32(from))
		if !on || island.Nodes > expr.Int(instance.Evaluate(cfg["m_maxIslandNodeSize"], nil)) {
			return false, true
		}
		if to, ok := instance.Evaluate(cfg["m_pathTo"], nil).(expr.Vec3); ok {
			if there, on := islands.IslandOf(point32(to)); on && there.ID == island.ID {
				return false, true
			}
		}
		return true, true
	case MainIslandWayClass:
		grid := n.Navigation()
		_, pawn, ok := n.AIOf(entity("m_controllerEntity"))
		if grid == nil || !ok {
			return nil, false
		}
		at, yaw, ok := n.Stand(pawn)
		if !ok {
			return nil, false
		}
		step := expr.Float(instance.Evaluate(cfg["m_distanceIncrement"], nil))
		most := expr.Float(instance.Evaluate(cfg["m_maxDistance"], nil))
		return MainIslandWay(islandsOf(n, grid), at, yaw, step, most), true
	case TacticalVolumeIDClass:
		grid := n.Navigation()
		at, ok := instance.Evaluate(cfg["m_position"], nil).(expr.Vec3)
		if grid == nil || !grid.HasTactical() || !ok {
			return nil, false
		}
		if v, in := grid.TacticalVolumeAt(point32(at)); in {
			return v.ID, true
		}
		return nil, true
	case TacticalCentroidClass:
		grid := n.Navigation()
		if grid == nil || !grid.HasTactical() {
			return nil, false
		}
		v, ok := grid.TacticalVolume(expr.Int(instance.Evaluate(cfg["m_volumeID"], nil)))
		if !ok {
			return nil, true
		}
		return expr.Vec3{X: float64(v.Centroid[0]), Y: float64(v.Centroid[1]), Z: float64(v.Centroid[2])}, true
	}
	return nil, false
}

func noControlObjective(class string) (expr.Value, bool) {
	switch class {
	case HasSquadDestClass:
		return false, true
	case SquadDestinationClass:
		return nil, true
	}
	return nil, false
}

// MainIslandWay is MainIslandWayClass's enum from a place and a yaw, on the islands of the set as it is cut: the first of the eight ways, at the nearest of the distances
// step, 2 step, ... up to most, whose column holds ground of the main island; 0 when none does.
func MainIslandWay(islands *nav.Islands, at expr.Vec3, yaw, step, most float64) int {
	if step <= 0 {
		return 0
	}
	sin, cos := math.Sincos(yaw)
	forward, right := [2]float64{sin, cos}, [2]float64{-cos, sin}
	for d := step; d <= most+1e-9; d += step {
		for i, way := range mainIslandWays {
			x := at.X + d*(way[0]*forward[0]+way[1]*right[0])
			z := at.Z + d*(way[0]*forward[1]+way[1]*right[1])
			if island, ok := islands.ColumnIsland(point32(expr.Vec3{X: x, Y: at.Y, Z: z})); ok && island.Main {
				return i + 1
			}
		}
	}
	return 0
}

// Volumes answers nodes.TacticalWorld and nodes.VolumeWorld from a map's navigation (Grid nil: none loaded, no volumes).
type Volumes struct{ Grid *nav.Grid }

// TacticalVolumeID is the volume of a place by the client's lookup (nav.Grid.TacticalVolumeAt); false for none.
func (v Volumes) TacticalVolumeID(at expr.Vec3) (int, bool) {
	if v.Grid == nil {
		return 0, false
	}
	volume, ok := v.Grid.TacticalVolumeAt(point32(at))
	return volume.ID, ok
}

// VolumeVisibility is how much of volume to volume from sees (nav.Grid.Visibility).
func (v Volumes) VolumeVisibility(from, to int) (float64, bool) {
	if v.Grid == nil {
		return 0, false
	}
	factor, listed := v.Grid.Visibility(from, to)
	return float64(factor), listed
}

// MainIslandVolume reports whether a volume's island is one of the map's main islands (m_mainIslandIDs).
func (v Volumes) MainIslandVolume(id int) bool {
	if v.Grid == nil {
		return false
	}
	volume, ok := v.Grid.TacticalVolume(id)
	return ok && v.Grid.MainIsland(volume.Island)
}

// HasVolumes reports whether the map has tactical volumes with their visibility.
func (v Volumes) HasVolumes() bool { return v.Grid != nil && v.Grid.HasVisibility() }

// volumes are the tactical volumes of the map of the AI this world runs.
func (w *BodyWorld) volumes() Volumes {
	if w.AI.Navigation == nil {
		return Volumes{}
	}
	return Volumes{Grid: w.AI.Navigation.Navigation()}
}

// TacticalVolumeID implements nodes.TacticalWorld (the flow tracker's volume output) on the AI's map.
func (w *BodyWorld) TacticalVolumeID(at expr.Vec3) (int, bool) {
	return w.volumes().TacticalVolumeID(at)
}

// VolumeVisibility implements nodes.VolumeWorld on the AI's map.
func (w *BodyWorld) VolumeVisibility(from, to int) (float64, bool) {
	return w.volumes().VolumeVisibility(from, to)
}

// MainIslandVolume implements nodes.VolumeWorld on the AI's map.
func (w *BodyWorld) MainIslandVolume(id int) bool { return w.volumes().MainIslandVolume(id) }

// HasVolumes implements nodes.VolumeWorld on the AI's map.
func (w *BodyWorld) HasVolumes() bool { return w.volumes().HasVolumes() }

func point32(v expr.Vec3) [3]float32 { return [3]float32{float32(v.X), float32(v.Y), float32(v.Z)} }

// IsNavigationClass reports whether NavigationAnswer answers a class.
func IsNavigationClass(class string) bool {
	switch class {
	case PathAreaClass, SmallIslandClass, MainIslandWayClass, DestinationClass, HasSquadDestClass, SquadDestinationClass, PathDestinationClass,
		TacticalVolumeIDClass, TacticalCentroidClass, squadPayloadClass, strategicGoalClass, squadCapPointClass, capPointTeamClass, capPointAttackedClass, onCapPointClass:
		return true
	}
	return false
}
