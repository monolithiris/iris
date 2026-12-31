import Nav.Heuristic
/-!
# T2: A* without reopening, with a consistent heuristic

The search is a transition system, so termination (and the `PathLimit` node cap) is not part of the model:
every statement is about a state that the search reaches, and about the node at which it halts.
-/
namespace Nav
open Classical
noncomputable section

variable {V : Type}

def upd {α β : Type} (f : α → β) (a : α) (b : β) : α → β := fun x => if x = a then b else f x

/-- A walk from `start` to `v` along `succ`, as the list of voxels, with its cost. -/
inductive Path (succ : V → List (V × Q)) (start : V) : V → List V → Q → Prop
  | nil : Path succ start start [start] 0
  | snoc {u : V} {l : List V} {c : Q} {v : V} {w : Q} :
      Path succ start u l c → (v, w) ∈ succ u → Path succ start v (l ++ [v]) (c + w)

def Reach (succ : V → List (V × Q)) (start v : V) (c : Q) : Prop := ∃ l, Path succ start v l c

/-- What the search needs of the instance: `h` consistent along every edge, and 0 on goal nodes. -/
structure Ok (succ : V → List (V × Q)) (h : V → Q) (goal : V → Prop) : Prop where
  cons : ∀ u m c, (m, c) ∈ succ u → h u ≤ c + h m
  hgoal : ∀ v, goal v → h v = 0

/-- State: `g v = none` is infinity (never generated); `way` is the stored way (parent chain) of a generated node. -/
structure St (V : Type) where
  g : V → Option Q
  closed : V → Prop
  way : V → List V

/-- `closed m || n.g + cost >= m.g` is exactly `closed m ∨ skipO (n.g+cost) (m.g)`. -/
def skipO (q : Q) (gm : Option Q) : Prop := ∃ y, gm = some y ∧ y ≤ q

noncomputable def relax (st : St V) (n : V) (x : Q) (mc : V × Q) : St V :=
  if st.closed mc.1 ∨ skipO (x + mc.2) (st.g mc.1) then st
  else { g := upd st.g mc.1 (some (x + mc.2)), closed := st.closed,
         way := upd st.way mc.1 (st.way n ++ [mc.1]) }

noncomputable def relaxAll (n : V) (x : Q) : St V → List (V × Q) → St V
  | st, [] => st
  | st, mc :: L => relaxAll n x (relax st n x mc) L

def close (st : St V) (n : V) : St V := { st with closed := fun v => v = n ∨ st.closed v }

section
variable (succ : V → List (V × Q)) (start : V) (goal : V → Prop) (h : V → Q)

def init : St V :=
  { g := fun v => if v = start then some 0 else none, closed := fun _ => False, way := fun v => [v] }

/-- `n` is what the open list pops: generated, open, with least `f = g + h`. -/
def Pick (st : St V) (n : V) : Prop :=
  (∃ x, st.g n = some x) ∧ ¬ st.closed n ∧
  ∀ o xo xn, ¬ st.closed o → st.g o = some xo → st.g n = some xn → xn + h n ≤ xo + h o

/-- One expansion: pop `n` (not a goal), close it, relax its successors in order. -/
def Step (st : St V) (n : V) (st' : St V) : Prop :=
  Pick h st n ∧ ¬ goal n ∧ ∃ x, st.g n = some x ∧ st' = relaxAll n x (close st n) (succ n)

/-- The search halts: the popped node is in the goal column. -/
def Found (st : St V) (n : V) : Prop := Pick h st n ∧ goal n

inductive Run : St V → Prop
  | init : Run (init start)
  | step {st n st'} : Run st → Step succ goal h st n st' → Run st'

end

/-! ### invariants -/

section
variable {succ : V → List (V × Q)} {start : V} {goal : V → Prop} {h : V → Q}

structure Inv (succ : V → List (V × Q)) (start : V) (goal : V → Prop) (st : St V) : Prop where
  i0 : ∃ x, st.g start = some x ∧ x ≤ 0
  i1 : ∀ v x, st.g v = some x → Path succ start v (st.way v) x
  i3 : ∀ v, st.closed v → ∃ x, st.g v = some x ∧ ∀ c, Reach succ start v c → x ≤ c
  i5 : ∀ p, st.closed p → ∀ x, st.g p = some x → ∀ m c, (m, c) ∈ succ p → ∃ y, st.g m = some y ∧ y ≤ x + c
  i8 : ∀ v, st.closed v → ¬ goal v

theorem inv_init : Inv succ start goal (init start) := by
  refine ⟨⟨0, by simp [init], Rat.le_refl⟩, ?_, ?_, ?_, ?_⟩
  · intro v x hv
    by_cases hs : v = start
    · subst hs; simp [init] at hv; subst hv; exact Path.nil
    · simp [init, hs] at hv
  · intro v hv; simp [init] at hv
  · intro p hp; simp [init] at hp
  · intro v hv; simp [init] at hv

theorem relax_closed (st : St V) (n : V) (x : Q) (mc : V × Q) : (relax st n x mc).closed = st.closed := by
  unfold relax; split <;> rfl

theorem relax_spec {st : St V} {n m : V} {x c : Q}
    (hI1 : ∀ v y, st.g v = some y → Path succ start v (st.way v) y)
    (hI3 : ∀ v, st.closed v → ∃ x', st.g v = some x' ∧ ∀ c, Reach succ start v c → x' ≤ c)
    (hn : st.g n = some x) (hm : (m, c) ∈ succ n) :
    (relax st n x (m, c)).closed = st.closed ∧
    (∀ v y, st.g v = some y → ∃ y', (relax st n x (m, c)).g v = some y' ∧ y' ≤ y) ∧
    (∀ v y, (relax st n x (m, c)).g v = some y → st.g v = some y ∨ (v = m ∧ y = x + c)) ∧
    (∀ v, st.closed v → (relax st n x (m, c)).g v = st.g v) ∧
    (∃ y, (relax st n x (m, c)).g m = some y ∧ y ≤ x + c) ∧
    (∀ v y, (relax st n x (m, c)).g v = some y → Path succ start v ((relax st n x (m, c)).way v) y) := by
  have hpath := Path.snoc (hI1 n x hn) hm
  by_cases hc : st.closed m ∨ skipO (x + c) (st.g m)
  · have e : relax st n x (m, c) = st := by unfold relax; simp only [hc, ite_true]
    rw [e]
    refine ⟨rfl, fun v y hv => ⟨y, hv, Rat.le_refl⟩, fun v y hv => Or.inl hv, fun _ _ => rfl, ?_, hI1⟩
    rcases hc with hc | ⟨y, hy, hle⟩
    · obtain ⟨xm, hxm, hopt⟩ := hI3 m hc
      exact ⟨xm, hxm, hopt _ ⟨_, hpath⟩⟩
    · exact ⟨y, hy, hle⟩
  · have hcl : ¬ st.closed m := fun h' => hc (Or.inl h')
    have e : relax st n x (m, c) = { g := upd st.g m (some (x + c)), closed := st.closed, way := upd st.way m (st.way n ++ [m]) } := by
      unfold relax; simp only [hc, ite_false]
    have hlt : ∀ y, st.g m = some y → x + c < y := by
      intro y hy; refine Classical.byContradiction fun hh => ?_; exact hc (Or.inr ⟨y, hy, by grind⟩)
    rw [e]
    refine ⟨rfl, ?_, ?_, ?_, ?_, ?_⟩
    · intro v y hv
      by_cases hvm : v = m
      · subst hvm; exact ⟨x + c, by simp [upd], by have := hlt y hv; grind⟩
      · exact ⟨y, by simp [upd, hvm, hv], Rat.le_refl⟩
    · intro v y hv
      by_cases hvm : v = m
      · subst hvm; simp [upd] at hv; exact Or.inr ⟨rfl, hv.symm⟩
      · simp [upd, hvm] at hv; exact Or.inl hv
    · intro v hv
      have : v ≠ m := fun h' => hcl (h' ▸ hv)
      simp [upd, this]
    · exact ⟨x + c, by simp [upd], Rat.le_refl⟩
    · intro v y hv
      by_cases hvm : v = m
      · subst hvm
        simp [upd] at hv ⊢; subst hv; exact hpath
      · simp [upd, hvm] at hv ⊢; exact hI1 v y hv

theorem relaxAll_spec (n : V) (x : Q) (L : List (V × Q)) :
    ∀ (st : St V),
    (∀ v y, st.g v = some y → Path succ start v (st.way v) y) →
    (∀ v, st.closed v → ∃ x', st.g v = some x' ∧ ∀ c, Reach succ start v c → x' ≤ c) →
    st.closed n → st.g n = some x → (∀ mc ∈ L, mc ∈ succ n) →
    (relaxAll n x st L).closed = st.closed ∧
    (∀ v y, st.g v = some y → ∃ y', (relaxAll n x st L).g v = some y' ∧ y' ≤ y) ∧
    (∀ v y, (relaxAll n x st L).g v = some y → st.g v = some y ∨ ∃ c, (v, c) ∈ L ∧ y = x + c) ∧
    (∀ v, st.closed v → (relaxAll n x st L).g v = st.g v) ∧
    (∀ m c, (m, c) ∈ L → ∃ y, (relaxAll n x st L).g m = some y ∧ y ≤ x + c) ∧
    (∀ v y, (relaxAll n x st L).g v = some y → Path succ start v ((relaxAll n x st L).way v) y) := by
  induction L with
  | nil =>
    intro st h1 h3 hcn hn _
    exact ⟨rfl, fun v y hv => ⟨y, hv, Rat.le_refl⟩, fun v y hv => Or.inl hv, fun _ _ => rfl,
      fun m c hm => by simp at hm, h1⟩
  | cons mc L ih =>
    intro st h1 h3 hcn hn hL
    obtain ⟨m, c⟩ := mc
    have hmem : (m, c) ∈ succ n := hL _ (List.mem_cons_self ..)
    obtain ⟨a1, a2, a3, a4, a5, a6⟩ := relax_spec (succ := succ) (start := start) h1 h3 hn hmem
    simp only [relaxAll]
    generalize hst1 : relax st n x (m, c) = st1 at a1 a2 a3 a4 a5 a6 ⊢
    have h3' : ∀ v, st1.closed v → ∃ x', st1.g v = some x' ∧ ∀ c, Reach succ start v c → x' ≤ c := by
      intro v hv
      rw [a1] at hv
      obtain ⟨x', hx', ho⟩ := h3 v hv
      exact ⟨x', by rw [a4 v hv]; exact hx', ho⟩
    have hn1 : st1.g n = some x := by rw [a4 n hcn]; exact hn
    obtain ⟨b1, b2, b3, b4, b5, b6⟩ := ih st1 a6 h3' (by rw [a1]; exact hcn) hn1 (fun mc' hmc' => hL _ (List.mem_cons_of_mem _ hmc'))
    refine ⟨by rw [b1, a1], ?_, ?_, ?_, ?_, b6⟩
    · intro v y hv
      obtain ⟨y1, hy1, hle1⟩ := a2 v y hv
      obtain ⟨y2, hy2, hle2⟩ := b2 v y1 hy1
      exact ⟨y2, hy2, by grind⟩
    · intro v y hv
      rcases b3 v y hv with h | ⟨c', hc', hy⟩
      · rcases a3 v y h with h | ⟨hvm, hy⟩
        · exact Or.inl h
        · exact Or.inr ⟨c, by simp [hvm], hy⟩
      · exact Or.inr ⟨c', List.mem_cons_of_mem _ hc', hy⟩
    · intro v hv
      rw [b4 v (by rw [a1]; exact hv), a4 v hv]
    · intro m' c' hm'
      rcases List.mem_cons.mp hm' with heq | hm''
      · have : m' = m ∧ c' = c := by simpa using heq
        obtain ⟨rfl, rfl⟩ := this
        obtain ⟨y1, hy1, hle1⟩ := a5
        obtain ⟨y2, hy2, hle2⟩ := b2 m' y1 hy1
        exact ⟨y2, hy2, by grind⟩
      · exact b5 m' c' hm''


/-- Frontier lemma: along any walk from `start` to `v` of cost `c`, either the open list holds a node `u` with
`f u ≤ c + h v`, or `v` is already closed with `g v ≤ c`. -/
theorem frontier {st : St V} (hI : Inv succ start goal st) (hok : Ok succ h goal)
    {v : V} {l : List V} {c : Q} (hp : Path succ start v l c) :
    (∃ u x, st.g u = some x ∧ ¬ st.closed u ∧ x + h u ≤ c + h v) ∨
    (st.closed v ∧ ∃ x, st.g v = some x ∧ x ≤ c) := by
  induction hp with
  | nil =>
    by_cases hcl : st.closed start
    · obtain ⟨x, hx, ho⟩ := hI.i3 start hcl
      exact Or.inr ⟨hcl, x, hx, ho 0 ⟨_, Path.nil⟩⟩
    · obtain ⟨x, hx, hle⟩ := hI.i0
      exact Or.inl ⟨start, x, hx, hcl, by grind⟩
  | @snoc u l c v w hp hm ih =>
    have hc := hok.cons u v w hm
    rcases ih with ⟨u0, x0, hx0, hcl0, hle⟩ | ⟨hcu, xu, hxu, hle⟩
    · exact Or.inl ⟨u0, x0, hx0, hcl0, by grind⟩
    · obtain ⟨y, hy, hyle⟩ := hI.i5 u hcu xu hxu v w hm
      by_cases hcv : st.closed v
      · exact Or.inr ⟨hcv, y, hy, by grind⟩
      · exact Or.inl ⟨v, y, hy, hcv, by grind⟩

/-- The node the open list pops has `g` equal to the true shortest distance. -/
theorem pick_optimal {st : St V} (hI : Inv succ start goal st) (hok : Ok succ h goal)
    {n : V} (hP : Pick h st n) {x : Q} (hx : st.g n = some x) :
    Reach succ start n x ∧ ∀ c, Reach succ start n c → x ≤ c := by
  obtain ⟨_, hncl, hmin⟩ := hP
  refine ⟨⟨_, hI.i1 n x hx⟩, ?_⟩
  rintro c ⟨l, hp⟩
  refine Classical.byContradiction fun hlt => ?_
  rcases frontier hI hok hp with ⟨u, xu, hxu, hcu, hle⟩ | ⟨hcl, _⟩
  · have := hmin u xu x hcu hxu hx
    grind
  · exact hncl hcl

/-- One expansion preserves the invariants. -/
theorem inv_step {st st' : St V} {n : V} (hI : Inv succ start goal st) (hok : Ok succ h goal)
    (hs : Step succ goal h st n st') : Inv succ start goal st' := by
  obtain ⟨hP, hng, x, hx, rfl⟩ := hs
  obtain ⟨hr, hopt⟩ := pick_optimal hI hok hP hx
  have hcl : (close st n).closed n := Or.inl rfl
  have h1 : ∀ v y, (close st n).g v = some y → Path succ start v ((close st n).way v) y := hI.i1
  have h3 : ∀ v, (close st n).closed v → ∃ x', (close st n).g v = some x' ∧
      ∀ c, Reach succ start v c → x' ≤ c := by
    intro v hv
    rcases hv with rfl | hv
    · exact ⟨x, hx, hopt⟩
    · exact hI.i3 v hv
  have hall : ∀ mc ∈ succ n, mc ∈ succ n := fun _ h => h
  obtain ⟨a1, a2, a3, a4, a5, a6⟩ := relaxAll_spec (succ := succ) (start := start) n x (succ n)
    (close st n) h1 h3 hcl hx hall
  refine ⟨?_, a6, ?_, ?_, ?_⟩
  · obtain ⟨x0, h0, hle⟩ := hI.i0
    obtain ⟨y, hy, hyle⟩ := a2 start x0 h0
    exact ⟨y, hy, by grind⟩
  · intro v hv
    rw [a1] at hv
    obtain ⟨x', hx', ho⟩ := h3 v hv
    exact ⟨x', by rw [a4 v hv]; exact hx', ho⟩
  · intro p hp x' hx' m c hm
    rw [a1] at hp
    rcases hp with rfl | hp
    · rw [a4 p hcl] at hx'
      have : x' = x := by
        have h2 : st.g p = some x' := hx'
        rw [hx] at h2; exact (Option.some.inj h2).symm
      subst this
      exact a5 m c hm
    · rw [a4 p (Or.inr hp)] at hx'
      obtain ⟨y, hy, hyle⟩ := hI.i5 p hp x' hx' m c hm
      obtain ⟨y', hy', hyle'⟩ := a2 m y hy
      exact ⟨y', hy', by grind⟩
  · intro v hv
    rw [a1] at hv
    rcases hv with rfl | hv
    · exact hng
    · exact hI.i8 v hv

theorem run_inv {st : St V} (hok : Ok succ h goal) (hr : Run succ start goal h st) :
    Inv succ start goal st := by
  induction hr with
  | init => exact inv_init
  | step _ hs ih => exact inv_step ih hok hs

/-- **T2, part 1.** `f` is nondecreasing along expansions: if `n` is expanded (value `xn`), and the next popped
node `n'` has `g`-value `xn'` in the resulting state, then `f n ≤ f n'`. (`Pick` covers both the next expansion
and the halting pop.) -/
theorem f_monotone {st st1 : St V} {n n' : V} (hok : Ok succ h goal)
    (hr : Run succ start goal h st) (hs : Step succ goal h st n st1) (hP : Pick h st1 n')
    {xn xn' : Q} (hxn : st.g n = some xn) (hxn' : st1.g n' = some xn') :
    xn + h n ≤ xn' + h n' := by
  have hI := run_inv hok hr
  obtain ⟨hPn, hng, x, hx, rfl⟩ := hs
  have hxx : x = xn := by rw [hx] at hxn; exact (Option.some.inj hxn)
  subst hxx
  obtain ⟨hr1, hopt⟩ := pick_optimal hI hok hPn hx
  have h1 : ∀ v y, (close st n).g v = some y → Path succ start v ((close st n).way v) y := hI.i1
  have h3 : ∀ v, (close st n).closed v → ∃ x', (close st n).g v = some x' ∧
      ∀ c, Reach succ start v c → x' ≤ c := by
    intro v hv
    rcases hv with rfl | hv
    · exact ⟨x, hx, hopt⟩
    · exact hI.i3 v hv
  obtain ⟨a1, a2, a3, a4, a5, a6⟩ := relaxAll_spec (succ := succ) (start := start) n x (succ n)
    (close st n) h1 h3 (Or.inl rfl) hx (fun _ h => h)
  rcases a3 n' xn' hxn' with hold | ⟨c, hc, hxc⟩
  · have hopen : ¬ st.closed n' := by
      intro hcl
      have := hP.2.1
      apply this; rw [a1]; exact Or.inr hcl
    exact hPn.2.2 n' xn' x hopen hold hx
  · have := hok.cons n n' c hc
    grind

/-- **T2, part 2 (correctness).** When the search halts at `n` (a goal-column node popped with least `f`):
its stored way is a walk from `start` to `n` of cost `x = g n`, and no walk from `start` to any goal-column node is
cheaper. So the returned way is a cheapest one. -/
theorem found_optimal {st : St V} {n : V} (hok : Ok succ h goal)
    (hr : Run succ start goal h st) (hF : Found goal h st n) {x : Q} (hx : st.g n = some x) :
    Path succ start n (st.way n) x ∧ goal n ∧ ∀ t c, goal t → Reach succ start t c → x ≤ c := by
  have hI := run_inv hok hr
  obtain ⟨hP, hg⟩ := hF
  refine ⟨hI.i1 n x hx, hg, ?_⟩
  rintro t c ht ⟨l, hp⟩
  rcases frontier hI hok hp with ⟨u, xu, hxu, hcu, hle⟩ | ⟨hcl, _⟩
  · have := hP.2.2 u xu x hcu hxu hx
    rw [hok.hgoal n hg] at this
    rw [hok.hgoal t ht] at hle
    grind
  · exact absurd ht (hI.i8 t hcl)

/-! ### T3: efficiency -/

/-- `C` is the optimal cost: some goal-column node is reached at cost `C` and none cheaper. -/
def Optimal (succ : V → List (V × Q)) (start : V) (goal : V → Prop) (C : Q) : Prop :=
  (∃ t, goal t ∧ Reach succ start t C) ∧ ∀ t c, goal t → Reach succ start t c → C ≤ c

/-- **T3, part 1 (nothing beyond `C*` is expanded).** Every node `A*` pops (to expand it, or to halt at it), at
whatever point of any run and with any tie-breaking, has `f = g + h ≤ C*`, and its `g` is its true distance. -/
theorem expanded_f_le_optimal {st : St V} {n : V} {C : Q} (hok : Ok succ h goal)
    (hr : Run succ start goal h st) (hP : Pick h st n) (hC : Optimal succ start goal C) :
    ∃ x, st.g n = some x ∧ Reach succ start n x ∧ (∀ c, Reach succ start n c → x ≤ c) ∧ x + h n ≤ C := by
  have hI := run_inv hok hr
  obtain ⟨x, hx⟩ := hP.1
  obtain ⟨hr1, hopt⟩ := pick_optimal hI hok hP hx
  refine ⟨x, hx, hr1, hopt, ?_⟩
  obtain ⟨⟨t, ht, l, hp⟩, _⟩ := hC
  rcases frontier hI hok hp with ⟨u, xu, hxu, hcu, hle⟩ | ⟨hcl, _⟩
  · have := hP.2.2 u xu x hcu hxu hx
    rw [hok.hgoal t ht] at hle
    grind
  · exact absurd ht (hI.i8 t hcl)

/-- **T3, part 2 (everything below `C*` is expanded).** When the search halts, every node `v` reachable by a walk
of cost `c` with `c + h v < C*` is closed (was expanded), under any tie-breaking. -/
theorem cheap_nodes_closed {st : St V} {n : V} {C : Q} (hok : Ok succ h goal)
    (hr : Run succ start goal h st) (hF : Found goal h st n) (hC : Optimal succ start goal C)
    {v : V} {c : Q} (hv : Reach succ start v c) (hlt : c + h v < C) : st.closed v := by
  have hI := run_inv hok hr
  obtain ⟨hP, hg⟩ := hF
  obtain ⟨x, hx⟩ := hP.1
  obtain ⟨l, hp⟩ := hv
  have hxC : C ≤ x := hC.2 n x hg ⟨_, hI.i1 n x hx⟩
  rcases frontier hI hok hp with ⟨u, xu, hxu, hcu, hle⟩ | ⟨hcl, _⟩
  · have := hP.2.2 u xu x hcu hxu hx
    rw [hok.hgoal n hg] at this
    grind
  · exact hcl

/-! ### Admissibility -/

/-- Admissibility: a consistent `h` never exceeds the cost of any walk to a goal node. -/
theorem admissible (hok : Ok succ h goal) {v t : V} {l : List V} {c : Q}
    (hp : Path succ v t l c) (ht : goal t) : h v ≤ c := by
  have : ∀ {t l c}, Path succ v t l c → h v ≤ c + h t := by
    intro t l c hp
    induction hp with
    | nil => grind
    | snoc _ hm ih => have := hok.cons _ _ _ hm; grind
  have := this hp
  rw [hok.hgoal t ht] at this
  grind

end
end
end Nav
