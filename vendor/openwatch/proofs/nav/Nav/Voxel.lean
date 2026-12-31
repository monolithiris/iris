import Nav.AStar
/-!
Link between T1 and T2/T3: a graph on voxels all of whose edges are `Move`s of the search, with the octile `h` and
the column goal test, satisfies the hypotheses `Ok` of the A* theorems.
-/
namespace Nav

/-- `n.v.X == goal.X && n.v.Z == goal.Z && abs(n.v.Y-goal.Y) <= 1` -/
def goalCol (goal v : Voxel) : Prop :=
  v.x = goal.x ∧ v.z = goal.z ∧ -1 ≤ v.y - goal.y ∧ v.y - goal.y ≤ 1

theorem ok_voxel (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (goal : Voxel)
    (succ : Voxel → List (Voxel × Q)) (hmoves : ∀ u m c, (m, c) ∈ succ u → Move d u m c) :
    Ok succ (h d goal) (goalCol goal) where
  cons := fun u m c hm => h_consistent d h1 h2 goal u m c (hmoves u m c hm)
  hgoal := fun v hv => h_goal_column d goal v hv.1 hv.2.1

end Nav
