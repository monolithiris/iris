import Nav.AStar
/-!
# T4: the optimizations preserve behaviour (as mathematical statements)
-/
namespace Nav
open Classical
noncomputable section

/-! ## (a) lazy pruning
Original, for a successor `m` of `n`: `if m.closed || n.g+cost >= m.g { skip }` else `m.g = n.g+cost`, where
`cost = base` or `2*base` (`dbl`, the value of `edge`).  `mg = none` is `+Inf`.
Lazy (bits.go order): test with `base` first, and only when that does not skip, evaluate `edge` and, if it
doubles, test again with `2*base`. -/

def origSkip (closed : Prop) (gn base : Q) (dbl : Bool) (mg : Option Q) : Prop :=
  closed ∨ skipO (gn + (if dbl then 2 * base else base)) mg

def lazySkip (closed : Prop) (gn base : Q) (dbl : Bool) (mg : Option Q) : Prop :=
  closed ∨ skipO (gn + base) mg ∨ (dbl = true ∧ skipO (gn + 2 * base) mg)

def origNew (closed : Prop) (gn base : Q) (dbl : Bool) (mg : Option Q) : Option Q :=
  if origSkip closed gn base dbl mg then mg else some (gn + (if dbl then 2 * base else base))

def lazyNew (closed : Prop) (gn base : Q) (dbl : Bool) (mg : Option Q) : Option Q :=
  if closed ∨ skipO (gn + base) mg then mg
  else if dbl = true ∧ skipO (gn + 2 * base) mg then mg
  else some (gn + (if dbl then 2 * base else base))

theorem skipO_mono {q q' : Q} {mg : Option Q} (h : q ≤ q') (hs : skipO q mg) : skipO q' mg := by
  obtain ⟨y, hy, hle⟩ := hs; exact ⟨y, hy, by grind⟩

/-- The first test never contradicts the original: when it skips, the original skips too, whatever `edge` says
(so `edge` need not be evaluated). -/
theorem lazy_first_test_sound {base : Q} (hb : 0 ≤ base) (closed : Prop) (gn : Q) (dbl : Bool)
    (mg : Option Q) (h : closed ∨ skipO (gn + base) mg) : origSkip closed gn base dbl mg := by
  unfold origSkip
  rcases h with h | h
  · exact Or.inl h
  · refine Or.inr (skipO_mono ?_ h)
    cases dbl <;> simp <;> grind

theorem lazy_skip_iff {base : Q} (hb : 0 ≤ base) (closed : Prop) (gn : Q) (dbl : Bool) (mg : Option Q) :
    lazySkip closed gn base dbl mg ↔ origSkip closed gn base dbl mg := by
  constructor
  · intro h
    rcases h with h | h | ⟨hd, h⟩
    · exact lazy_first_test_sound hb closed gn dbl mg (Or.inl h)
    · exact lazy_first_test_sound hb closed gn dbl mg (Or.inr h)
    · subst hd; exact Or.inr (by simpa using h)
  · intro h
    unfold origSkip at h
    cases dbl
    · simp at h; rcases h with h | h
      · exact Or.inl h
      · exact Or.inr (Or.inl h)
    · simp at h; rcases h with h | h
      · exact Or.inl h
      · exact Or.inr (Or.inr ⟨rfl, h⟩)

/-- The lazy test and the original produce the same new `g` of `m` (and so the same decision to update). -/
theorem lazy_eq_orig {base : Q} (hb : 0 ≤ base) (closed : Prop) (gn : Q) (dbl : Bool) (mg : Option Q) :
    lazyNew closed gn base dbl mg = origNew closed gn base dbl mg := by
  unfold lazyNew origNew
  by_cases h1 : closed ∨ skipO (gn + base) mg
  · rw [if_pos h1, if_pos (lazy_first_test_sound hb closed gn dbl mg h1)]
  · by_cases h2 : dbl = true ∧ skipO (gn + 2 * base) mg
    · rw [if_neg h1, if_pos h2,
        if_pos ((lazy_skip_iff hb closed gn dbl mg).mp (Or.inr (Or.inr h2)))]
    · have hn : ¬ origSkip closed gn base dbl mg := by
        intro hh
        rcases (lazy_skip_iff hb closed gn dbl mg).mpr hh with a | b | c
        · exact h1 (Or.inl a)
        · exact h1 (Or.inr b)
        · exact h2 c
      rw [if_neg h1, if_neg h2, if_neg hn]

/-! ## (b) memoization of a pure function -/

def memo {α β : Type} (f : α → β) (c : α → Option β) (a : α) : β × (α → Option β) :=
  match c a with
  | some b => (b, c)
  | none => (f a, upd c a (some (f a)))

/-- Every cached value is what `f` returns. -/
def Sound {α β : Type} (f : α → β) (c : α → Option β) : Prop := ∀ a b, c a = some b → b = f a

theorem memo_result {α β : Type} {f : α → β} {c : α → Option β} (hs : Sound f c) (a : α) :
    (memo f c a).1 = f a := by
  unfold memo
  cases hc : c a with
  | none => rfl
  | some b => exact hs a b hc

theorem memo_sound {α β : Type} {f : α → β} {c : α → Option β} (hs : Sound f c) (a : α) :
    Sound f (memo f c a).2 := by
  unfold memo
  cases hc : c a with
  | none =>
    intro x b hb
    simp only [upd] at hb
    by_cases hx : x = a
    · subst hx; simp at hb; exact hb.symm
    · simp [hx] at hb; exact hs x b hb
  | some b0 => exact hs

def memoList {α β : Type} (f : α → β) : (α → Option β) → List α → List β × (α → Option β)
  | c, [] => ([], c)
  | c, a :: as =>
    let r := memo f c a
    let r' := memoList f r.2 as
    (r.1 :: r'.1, r'.2)

/-- A whole sequence of memoized calls (`edge` per voxel, `bridged` per (voxel, direction)) answers exactly
what the same calls to the uncached function answer, from any sound cache (in particular the empty one). -/
theorem memoList_eq {α β : Type} (f : α → β) :
    ∀ (as : List α) (c : α → Option β), Sound f c → (memoList f c as).1 = as.map f ∧ Sound f (memoList f c as).2 := by
  intro as
  induction as with
  | nil => intro c hs; exact ⟨rfl, hs⟩
  | cons a as ih =>
    intro c hs
    obtain ⟨h1, h2⟩ := ih (memo f c a).2 (memo_sound hs a)
    simp only [memoList, List.map_cons]
    exact ⟨by rw [memo_result hs, h1], h2⟩

theorem empty_cache_sound {α β : Type} (f : α → β) : Sound f (fun _ => none) := by
  intro a b h; simp at h

/-! ## (c) packed key -/

def pack (x y z : Nat) : Nat := x * 4294967296 + y * 262144 + z
def unpackX (k : Nat) : Nat := k / 4294967296
def unpackY (k : Nat) : Nat := k / 262144 % 16384
def unpackZ (k : Nat) : Nat := k % 262144

theorem unpack_pack {x y z : Nat} (hx : x < 262144) (hy : y < 16384) (hz : z < 262144) :
    unpackX (pack x y z) = x ∧ unpackY (pack x y z) = y ∧ unpackZ (pack x y z) = z := by
  unfold unpackX unpackY unpackZ pack
  omega

theorem pack_unpack {k : Nat} (hk : k < 1125899906842624) :
    pack (unpackX k) (unpackY k) (unpackZ k) = k := by
  unfold unpackX unpackY unpackZ pack
  omega

theorem pack_injective {x y z x' y' z' : Nat} (hx : x < 262144) (hy : y < 16384) (hz : z < 262144)
    (hx' : x' < 262144) (hy' : y' < 16384) (hz' : z' < 262144)
    (h : pack x y z = pack x' y' z') : x = x' ∧ y = y' ∧ z = z' := by
  have a := unpack_pack hx hy hz
  have b := unpack_pack hx' hy' hz'
  rw [h] at a
  grind

/-- The key stays below `2^50`, so it fits a `uint64` (and a `uint32` per axis is not needed). -/
theorem pack_lt {x y z : Nat} (hx : x < 262144) (hy : y < 16384) (hz : z < 262144) :
    pack x y z < 1125899906842624 := by
  unfold pack; omega

/-! ## (d), (e) the bit of a voxel in a 64³ cell

Exactly the bit operations of `edgeSet.holds` (block, word in block, bit in word) and of the rebuild of the voxel
from them. -/

def blockOf (x y z : Nat) : Nat := ((x >>> 4) <<< 4) ||| ((z >>> 4) <<< 2) ||| (y >>> 4)
def wordOf (x y z : Nat) : Nat :=
  ((((x >>> 2) &&& 3) <<< 4) ||| (((z >>> 2) &&& 3) <<< 2)) ||| ((y >>> 2) &&& 3)
def bitOf (x y z : Nat) : Nat := (((x &&& 3) <<< 4) ||| ((z &&& 3) <<< 2)) ||| (y &&& 3)

def unX (b w i : Nat) : Nat := (((b >>> 4) <<< 4) ||| (((w >>> 4) &&& 3) <<< 2)) ||| ((i >>> 4) &&& 3)
def unY (b w i : Nat) : Nat := ((((b &&& 3) <<< 4) ||| ((w &&& 3) <<< 2))) ||| (i &&& 3)
def unZ (b w i : Nat) : Nat :=
  ((((b >>> 2) &&& 3) <<< 4) ||| (((w >>> 2) &&& 3) <<< 2)) ||| ((i >>> 2) &&& 3)

/-- Three base-4 digits `a b c` as `a<<4 | b<<2 | c`: the shape of every address and rebuild above. -/
def mk (a b c : Nat) : Nat := ((a <<< 4) ||| (b <<< 2)) ||| c

theorem blockOf_mk (x y z : Nat) : blockOf x y z = mk (x >>> 4) (z >>> 4) (y >>> 4) := rfl
theorem wordOf_mk (x y z : Nat) :
    wordOf x y z = mk ((x >>> 2) &&& 3) ((z >>> 2) &&& 3) ((y >>> 2) &&& 3) := rfl
theorem bitOf_mk (x y z : Nat) : bitOf x y z = mk (x &&& 3) (z &&& 3) (y &&& 3) := rfl
theorem unX_mk (b w i : Nat) : unX b w i = mk (b >>> 4) ((w >>> 4) &&& 3) ((i >>> 4) &&& 3) := rfl
theorem unY_mk (b w i : Nat) : unY b w i = mk (b &&& 3) (w &&& 3) (i &&& 3) := rfl
theorem unZ_mk (b w i : Nat) :
    unZ b w i = mk ((b >>> 2) &&& 3) ((w >>> 2) &&& 3) ((i >>> 2) &&& 3) := rfl

-- Each of these is checked over at most 64 cases.
theorem mk_hi : ∀ a, a < 4 → ∀ b, b < 4 → ∀ c, c < 4 → mk a b c >>> 4 = a := by decide
theorem mk_mid : ∀ a, a < 4 → ∀ b, b < 4 → ∀ c, c < 4 → (mk a b c >>> 2) &&& 3 = b := by decide
theorem mk_lo : ∀ a, a < 4 → ∀ b, b < 4 → ∀ c, c < 4 → mk a b c &&& 3 = c := by decide
theorem mk_lt : ∀ a, a < 4 → ∀ b, b < 4 → ∀ c, c < 4 → mk a b c < 64 := by decide
theorem and3_self : ∀ a, a < 4 → a &&& 3 = a := by decide
theorem digits : ∀ x, x < 64 → mk (x >>> 4) ((x >>> 2) &&& 3) (x &&& 3) = x := by decide
theorem hi_lt : ∀ x, x < 64 → x >>> 4 < 4 := by decide
theorem and3_lt (x : Nat) : x &&& 3 < 4 := by
  have : x &&& 3 ≤ 3 := Nat.and_le_right
  omega

/-- (e) rebuilding the coordinates from (block, word, bit) inverts (block, word, bit) of the coordinates, on 0..63. -/
theorem rebuild_blockwordbit {x y z : Nat} (hx : x < 64) (hy : y < 64) (hz : z < 64) :
    unX (blockOf x y z) (wordOf x y z) (bitOf x y z) = x ∧
    unY (blockOf x y z) (wordOf x y z) (bitOf x y z) = y ∧
    unZ (blockOf x y z) (wordOf x y z) (bitOf x y z) = z := by
  have xh := hi_lt x hx; have yh := hi_lt y hy; have zh := hi_lt z hz
  have xm := and3_lt (x >>> 2); have ym := and3_lt (y >>> 2); have zm := and3_lt (z >>> 2)
  have xl := and3_lt x; have yl := and3_lt y; have zl := and3_lt z
  refine ⟨?_, ?_, ?_⟩
  · rw [unX_mk, blockOf_mk, wordOf_mk, bitOf_mk, mk_hi _ xh _ zh _ yh, mk_hi _ xm _ zm _ ym,
      mk_hi _ xl _ zl _ yl, and3_self _ xm, and3_self _ xl]
    exact digits x hx
  · rw [unY_mk, blockOf_mk, wordOf_mk, bitOf_mk, mk_lo _ xh _ zh _ yh, mk_lo _ xm _ zm _ ym,
      mk_lo _ xl _ zl _ yl]
    exact digits y hy
  · rw [unZ_mk, blockOf_mk, wordOf_mk, bitOf_mk, mk_mid _ xh _ zh _ yh, mk_mid _ xm _ zm _ ym,
      mk_mid _ xl _ zl _ yl]
    exact digits z hz

/-- (d) conversely, every (block, word, bit) in 0..63 is the address of exactly the rebuilt voxel, which lies in 0..63. -/
theorem blockwordbit_rebuild {b w i : Nat} (hb : b < 64) (hw : w < 64) (hi : i < 64) :
    unX b w i < 64 ∧ unY b w i < 64 ∧ unZ b w i < 64 ∧
    blockOf (unX b w i) (unY b w i) (unZ b w i) = b ∧
    wordOf (unX b w i) (unY b w i) (unZ b w i) = w ∧
    bitOf (unX b w i) (unY b w i) (unZ b w i) = i := by
  have bh := hi_lt b hb; have wh := hi_lt w hw; have ih := hi_lt i hi
  have bm := and3_lt (b >>> 2); have wm := and3_lt (w >>> 2); have im := and3_lt (i >>> 2)
  have bl := and3_lt b; have wl := and3_lt w; have il := and3_lt i
  have wh' := and3_lt (w >>> 4); have ih' := and3_lt (i >>> 4)
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · rw [unX_mk]; exact mk_lt _ bh _ wh' _ ih'
  · rw [unY_mk]; exact mk_lt _ bl _ wl _ il
  · rw [unZ_mk]; exact mk_lt _ bm _ wm _ im
  · rw [blockOf_mk, unX_mk, unY_mk, unZ_mk, mk_hi _ bh _ wh' _ ih', mk_hi _ bm _ wm _ im,
      mk_hi _ bl _ wl _ il]
    exact digits b hb
  · rw [wordOf_mk, unX_mk, unY_mk, unZ_mk, mk_mid _ bh _ wh' _ ih', mk_mid _ bm _ wm _ im,
      mk_mid _ bl _ wl _ il]
    have e : (w >>> 4) &&& 3 = w >>> 4 := and3_self _ (hi_lt w hw)
    rw [e]; exact digits w hw
  · rw [bitOf_mk, unX_mk, unY_mk, unZ_mk, mk_lo _ bh _ wh' _ ih', mk_lo _ bm _ wm _ im,
      mk_lo _ bl _ wl _ il]
    have e : (i >>> 4) &&& 3 = i >>> 4 := and3_self _ (hi_lt i hi)
    rw [e]; exact digits i hi

theorem address_lt {x y z : Nat} (hx : x < 64) (hy : y < 64) (hz : z < 64) :
    blockOf x y z < 64 ∧ wordOf x y z < 64 ∧ bitOf x y z < 64 := by
  have xh := hi_lt x hx; have yh := hi_lt y hy; have zh := hi_lt z hz
  refine ⟨?_, ?_, ?_⟩
  · rw [blockOf_mk]; exact mk_lt _ xh _ zh _ yh
  · rw [wordOf_mk]; exact mk_lt _ (and3_lt _) _ (and3_lt _) _ (and3_lt _)
  · rw [bitOf_mk]; exact mk_lt _ (and3_lt _) _ (and3_lt _) _ (and3_lt _)

/-- Reading the stored bit at the address of `(x,y,z)` is exactly the predicate, when the bits were filled
by rebuilding each address's voxel and asking the predicate (as `holds` does with `g.edge`). -/
theorem bit_read_eq_predicate (P : Nat → Nat → Nat → Bool) {x y z : Nat}
    (hx : x < 64) (hy : y < 64) (hz : z < 64) :
    let stored : Nat → Nat → Nat → Bool := fun b w i => P (unX b w i) (unY b w i) (unZ b w i)
    stored (blockOf x y z) (wordOf x y z) (bitOf x y z) = P x y z := by
  intro stored
  obtain ⟨h1, h2, h3⟩ := rebuild_blockwordbit hx hy hz
  show P _ _ _ = _
  rw [h1, h2, h3]

end
end Nav
