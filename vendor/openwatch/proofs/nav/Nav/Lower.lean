import Nav.AStar
/-!
# T3, part 3: no correct algorithm may skip a node with `f < C*` (Dechter-Pearl)

An algorithm is a deterministic function from the transcript of what it has learnt (for each node it asked
about, that node's successor list) to its next action: ask about a node, or return a way.  It is given
`start`, `goal` and `h` (they are fixed parameters of the algorithm); it learns the graph only through
those answers.  This is the information model of Dechter and Pearl.
-/
namespace Nav
open Classical

variable {V : Type}

inductive Act (V : Type) where
  | expand (v : V)
  | ret (way : List V)

abbrev Transcript (V : Type) := List (V × List (V × Q))

structure Alg (V : Type) where
  next : Transcript V → Act V

inductive Trans (A : Alg V) (succ : V → List (V × Q)) : Transcript V → Prop
  | nil : Trans A succ []
  | step {t : Transcript V} {v : V} : Trans A succ t → A.next t = .expand v →
      Trans A succ (t ++ [(v, succ v)])

def Returns (A : Alg V) (succ : V → List (V × Q)) (t : Transcript V) (w : List V) : Prop :=
  Trans A succ t ∧ A.next t = .ret w

/-- The way `w` is a cheapest way from `start` to a goal node. -/
def OptWay (succ : V → List (V × Q)) (start : V) (goal : V → Prop) (w : List V) : Prop :=
  ∃ c t, Path succ start t w c ∧ goal t ∧ ∀ t' c', goal t' → Reach succ start t' c' → c ≤ c'

/-- The algorithm is correct on every instance (graph) the heuristic `h` is consistent for. -/
def Correct (A : Alg V) (start : V) (goal : V → Prop) (h : V → Q) : Prop :=
  ∀ succ, Ok succ h goal → ∀ t w, Returns A succ t w → OptWay succ start goal w

theorem trans_congr {A : Alg V} {succ succ' : V → List (V × Q)} {t : Transcript V}
    (ht : Trans A succ t) (hag : ∀ e ∈ t, succ' e.1 = succ e.1) : Trans A succ' t := by
  induction ht with
  | nil => exact Trans.nil
  | @step t v _ hn ih =>
    have h1 : succ' v = succ v := hag (v, succ v) (by simp)
    have := Trans.step (A := A) (succ := succ') (ih (fun e he => hag e (by simp [he]))) hn
    rw [h1] at this
    exact this

theorem path_mono {succ succ' : V → List (V × Q)} {start : V}
    (hsub : ∀ u e, e ∈ succ u → e ∈ succ' u) {v : V} {l : List V} {c : Q}
    (hp : Path succ start v l c) : Path succ' start v l c := by
  induction hp with
  | nil => exact Path.nil
  | snoc _ hm ih => exact Path.snoc ih (hsub _ _ hm)

/-- A fresh node has no incoming edge, so no walk from another node passes through it. -/
theorem path_fresh {succ : V → List (V × Q)} {start tf : V}
    (hfresh : ∀ u c, (tf, c) ∉ succ u) (hs : tf ≠ start) {v : V} {l : List V} {c : Q}
    (hp : Path succ start v l c) : ∀ x ∈ l, x ≠ tf := by
  induction hp with
  | nil => intro x hx; simp at hx; rw [hx]; exact hs.symm
  | @snoc u l c v w _ hm ih =>
    intro x hx
    rcases List.mem_append.mp hx with hx | hx
    · exact ih x hx
    · simp at hx; rw [hx]; intro e; subst e; exact hfresh _ _ hm

/-- **T3, part 3.** Let `A` be correct on all instances that `h` is consistent for, let it return the way `w`
(a cheapest way, of cost `C*`) after the transcript `t`, and let `tf` be a spare goal node that no edge of the
instance enters.  Then every node `n` reachable by a walk of cost `c` with `c + h n < C*` appears in the
transcript: `A` asked about it.  Equivalently: an algorithm that skips such a node returns, on the instance
with one extra edge `n → tf` of cost `h n` (on which `h` is still consistent, and which `A` cannot tell apart
from the original), the same non-optimal way. -/
theorem skip_is_not_correct {A : Alg V} {start : V} {goal : V → Prop} {h : V → Q}
    (hA : Correct A start goal h) {succ : V → List (V × Q)} (hok : Ok succ h goal)
    {t : Transcript V} {w : List V} (hret : Returns A succ t w)
    {tf : V} (htf : goal tf) (hs : tf ≠ start) (hfresh : ∀ u c, (tf, c) ∉ succ u)
    {C : Q} {tg : V} (hw : Path succ start tg w C)
    (hmin : ∀ t' c', goal t' → Reach succ start t' c' → C ≤ c')
    {n : V} {c : Q} (hn : Reach succ start n c) (hlt : c + h n < C) :
    ∃ e ∈ t, e.1 = n := by
  refine Classical.byContradiction fun hno => ?_
  have hno' : ∀ e ∈ t, e.1 ≠ n := fun e he heq => hno ⟨e, he, heq⟩
  let succ' : V → List (V × Q) := fun u => if u = n then (tf, h n) :: succ n else succ u
  have hs1 : ∀ u, u = n → succ' u = (tf, h n) :: succ n := by
    intro u hu; subst hu; simp [succ']
  have hs2 : ∀ u, u ≠ n → succ' u = succ u := by
    intro u hu; simp [succ', hu]
  have hsub : ∀ u e, e ∈ succ u → e ∈ succ' u := by
    intro u e he
    by_cases hu : u = n
    · rw [hs1 u hu]; subst hu; exact List.mem_cons_of_mem _ he
    · rw [hs2 u hu]; exact he
  have hok' : Ok succ' h goal := by
    refine ⟨?_, hok.hgoal⟩
    intro u m c' hm
    by_cases hu : u = n
    · rw [hs1 u hu] at hm
      subst hu
      rcases List.mem_cons.mp hm with heq | hm
      · have : m = tf ∧ c' = h u := by simpa using heq
        obtain ⟨rfl, rfl⟩ := this
        rw [hok.hgoal _ htf]; grind
      · exact hok.cons _ _ _ hm
    · rw [hs2 u hu] at hm; exact hok.cons _ _ _ hm
  have hret' : Returns A succ' t w := by
    refine ⟨trans_congr hret.1 ?_, hret.2⟩
    intro e he
    exact hs2 e.1 (hno' e he)
  obtain ⟨c', t', hp', hg', hopt'⟩ := hA succ' hok' t w hret'
  -- the new walk to `tf`
  have hnew : Reach succ' start tf (c + h n) := by
    obtain ⟨l, hl⟩ := hn
    refine ⟨l ++ [tf], ?_⟩
    have := Path.snoc (succ := succ') (path_mono hsub hl) (show (tf, h n) ∈ succ' n by rw [hs1 n rfl]; simp)
    exact this
  have hle : c' ≤ c + h n := hopt' tf _ htf hnew
  -- `w` avoids `tf`, so it is a walk of the original instance with the same cost
  have hnf := path_fresh hfresh hs hw
  have hback : ∀ {v l c}, Path succ' start v l c → (∀ x ∈ l, x ≠ tf) → Path succ start v l c := by
    intro v l c hp
    induction hp with
    | nil => intro _; exact Path.nil
    | @snoc u l c v w hp hm ih =>
      intro hl
      have hl' : ∀ x ∈ l, x ≠ tf := fun x hx => hl x (List.mem_append_left _ hx)
      have hvt : v ≠ tf := hl v (by simp)
      refine Path.snoc (ih hl') ?_
      by_cases hu : u = n
      · rw [hs1 u hu] at hm
        rcases List.mem_cons.mp hm with heq | hm
        · exact absurd (by simpa using heq : v = tf ∧ w = h n).1 hvt
        · rw [hu]; exact hm
      · rw [hs2 u hu] at hm; exact hm
  have hwtf : ∀ x ∈ w, x ≠ tf := hnf
  have hp'' := hback hp' hwtf
  have : C ≤ c' := hmin t' c' hg' ⟨w, hp''⟩
  grind

end Nav
