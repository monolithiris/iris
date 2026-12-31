/-!
# T1: the octile heuristic is consistent over every edge of the search

Weights are rationals; `d` is the diagonal cost, assumed only to satisfy `1 ≤ d ≤ 2`.
-/
namespace Nav

abbrev Q := Rat

structure Voxel where
  x : Int
  y : Int
  z : Int

def qmax (a b : Q) : Q := if a ≤ b then b else a
def qmin (a b : Q) : Q := if a ≤ b then a else b

/-- `max(|a|,|b|) + (d-1)*min(|a|,|b|)`, `a b` the column offsets. -/
def hcol (d : Q) (a b : Int) : Q :=
  qmax (a.natAbs : Q) (b.natAbs : Q) + (d - 1) * qmin (a.natAbs : Q) (b.natAbs : Q)

/-- h of path.go's `searchAround`: only the column offset to the goal matters, not y. -/
def h (d : Q) (goal v : Voxel) : Q := hcol d (v.x - goal.x) (v.z - goal.z)

private def L1 (d : Q) (a b : Int) : Q := (a.natAbs : Q) + (d - 1) * (b.natAbs : Q)
private def L2 (d : Q) (a b : Int) : Q := (b.natAbs : Q) + (d - 1) * (a.natAbs : Q)

private theorem natAbs_add_le_Q (a b : Int) : ((a + b).natAbs : Q) ≤ (a.natAbs : Q) + (b.natAbs : Q) := by
  have : (a + b).natAbs ≤ a.natAbs + b.natAbs := Int.natAbs_add_le a b
  exact_mod_cast this

private theorem hcol_eq (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (a b : Int) :
    hcol d a b = if L1 d a b ≤ L2 d a b then L2 d a b else L1 d a b := by
  unfold hcol qmax qmin L1 L2
  generalize (a.natAbs : Q) = x
  generalize (b.natAbs : Q) = z
  have e0 : 0 ≤ d - 1 := by grind
  have e1 : 0 ≤ 2 - d := by grind
  by_cases hxz : x ≤ z
  · have := Rat.mul_nonneg e1 (show 0 ≤ z - x by grind)
    grind
  · have := Rat.mul_nonneg e1 (show 0 ≤ x - z by grind)
    grind

private theorem L1_le (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (a b : Int) : L1 d a b ≤ hcol d a b := by
  rw [hcol_eq d h1 h2]; split <;> grind
private theorem L2_le (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (a b : Int) : L2 d a b ≤ hcol d a b := by
  rw [hcol_eq d h1 h2]; split <;> grind

private theorem L1_add (d : Q) (h1 : 1 ≤ d) (a1 b1 a2 b2 : Int) :
    L1 d (a1 + a2) (b1 + b2) ≤ L1 d a1 b1 + L1 d a2 b2 := by
  unfold L1
  have e0 : 0 ≤ d - 1 := by grind
  have ha := natAbs_add_le_Q a1 a2
  have hb := natAbs_add_le_Q b1 b2
  have := Rat.mul_nonneg e0 (show 0 ≤ ((b1.natAbs : Q) + b2.natAbs) - ((b1 + b2).natAbs : Q) by grind)
  grind
private theorem L2_add (d : Q) (h1 : 1 ≤ d) (a1 b1 a2 b2 : Int) :
    L2 d (a1 + a2) (b1 + b2) ≤ L2 d a1 b1 + L2 d a2 b2 := by
  unfold L2
  have e0 : 0 ≤ d - 1 := by grind
  have ha := natAbs_add_le_Q a1 a2
  have hb := natAbs_add_le_Q b1 b2
  have := Rat.mul_nonneg e0 (show 0 ≤ ((a1.natAbs : Q) + a2.natAbs) - ((a1 + a2).natAbs : Q) by grind)
  grind

/-- The octile length is subadditive (a norm, for `1 ≤ d ≤ 2`). -/
theorem hcol_add (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (a1 b1 a2 b2 : Int) :
    hcol d (a1 + a2) (b1 + b2) ≤ hcol d a1 b1 + hcol d a2 b2 := by
  rw [hcol_eq d h1 h2 (a1 + a2) (b1 + b2)]
  have := L1_add d h1 a1 b1 a2 b2
  have := L2_add d h1 a1 b1 a2 b2
  have := L1_le d h1 h2 a1 b1
  have := L2_le d h1 h2 a1 b1
  have := L1_le d h1 h2 a2 b2
  have := L2_le d h1 h2 a2 b2
  split <;> grind

theorem hcol_neg (d : Q) (a b : Int) : hcol d (-a) (-b) = hcol d a b := by
  simp [hcol, Int.natAbs_neg]

theorem hcol_nonneg (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (a b : Int) : 0 ≤ hcol d a b := by
  have := L1_le d h1 h2 a b
  have : (0:Q) ≤ L1 d a b := by
    unfold L1
    have e0 : 0 ≤ d - 1 := by grind
    have := Rat.mul_nonneg e0 (show (0:Q) ≤ (b.natAbs : Q) by exact_mod_cast Nat.zero_le _)
    have : (0:Q) ≤ (a.natAbs : Q) := by exact_mod_cast Nat.zero_le _
    grind
  grind

/-! ## The edges of `searchAround`

A move goes along a direction `(dx,dz) ∈ {-1,0,1}²`, not both 0, over `span ≥ 1` columns (`span = 1` for `step`,
`span = i ≥ 2` for `bridged`); `y` is free. Its cost is `span` (straight) or `span*d` (diagonal), doubled when the
destination is near the walkable edge (`dbl`). -/

def Dir (dx dz : Int) : Prop := -1 ≤ dx ∧ dx ≤ 1 ∧ -1 ≤ dz ∧ dz ≤ 1 ∧ ¬ (dx = 0 ∧ dz = 0)

def base (d : Q) (dx dz : Int) (span : Nat) : Q :=
  if dx = 0 ∨ dz = 0 then (span : Q) else (span : Q) * d

def cost (d : Q) (dx dz : Int) (span : Nat) (dbl : Bool) : Q :=
  if dbl then 2 * base d dx dz span else base d dx dz span

/-- `w` is reached from `v` by one edge of the search, with that edge's cost `c`. -/
def Move (d : Q) (v w : Voxel) (c : Q) : Prop :=
  ∃ (dx dz : Int) (span : Nat) (dbl : Bool), Dir dx dz ∧ 1 ≤ span ∧
    w.x = v.x + dx * span ∧ w.z = v.z + dz * span ∧ c = cost d dx dz span dbl

theorem hcol_dir (d : Q) (dx dz : Int) (hd : Dir dx dz) (span : Nat) :
    hcol d (dx * span) (dz * span) = base d dx dz span := by
  obtain ⟨a1, a2, b1, b2, hne⟩ := hd
  have hs : ∀ k : Int, (k * (span : Int)).natAbs = k.natAbs * span := by
    intro k; simp [Int.natAbs_mul]
  unfold hcol base
  rw [hs, hs]
  have hx : dx = -1 ∨ dx = 0 ∨ dx = 1 := by omega
  have hz : dz = -1 ∨ dz = 0 ∨ dz = 1 := by omega
  have hsp : (0:Q) ≤ (span : Q) := by exact_mod_cast Nat.zero_le _
  rcases hx with rfl | rfl | rfl <;> rcases hz with rfl | rfl | rfl <;>
    simp_all [qmax, qmin] <;> grind

/-- The doubled/undoubled cost never undercuts the base cost. -/
theorem base_nonneg (d : Q) (h1 : 1 ≤ d) (dx dz : Int) (span : Nat) : 0 ≤ base d dx dz span := by
  have hsp : (0:Q) ≤ (span : Q) := by exact_mod_cast Nat.zero_le _
  unfold base; split
  · exact hsp
  · exact Rat.mul_nonneg hsp (by grind)

theorem cost_ge_base (d : Q) (h1 : 1 ≤ d) (dx dz : Int) (span : Nat) (dbl : Bool) :
    base d dx dz span ≤ cost d dx dz span dbl := by
  have := base_nonneg d h1 dx dz span
  unfold cost; split <;> grind

/-- **T1 (consistency).** For every edge of the search (level, bridged, doubled or not),
`h v ≤ cost + h w`. -/
theorem h_consistent (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (goal v w : Voxel) (c : Q)
    (m : Move d v w c) : h d goal v ≤ c + h d goal w := by
  obtain ⟨dx, dz, span, dbl, dir, sp, wx, wz, ce⟩ := m
  subst ce
  have key := hcol_add d h1 h2 (w.x - goal.x) (w.z - goal.z) (-(dx * span)) (-(dz * span))
  have e1 : w.x - goal.x + -(dx * (span:Int)) = v.x - goal.x := by omega
  have e2 : w.z - goal.z + -(dz * (span:Int)) = v.z - goal.z := by omega
  rw [e1, e2, hcol_neg, hcol_dir d dx dz dir span] at key
  have := cost_ge_base d h1 dx dz span dbl
  unfold h
  grind

/-- h is 0 on the whole goal column (any y, in particular `|Δy| ≤ 1`), and nonnegative everywhere. -/
theorem h_goal_column (d : Q) (goal v : Voxel) (hx : v.x = goal.x) (hz : v.z = goal.z) : h d goal v = 0 := by
  simp [h, hcol, hx, hz, qmax, qmin] <;> grind

theorem h_nonneg (d : Q) (h1 : 1 ≤ d) (h2 : d ≤ 2) (goal v : Voxel) : 0 ≤ h d goal v :=
  hcol_nonneg d h1 h2 _ _

end Nav
