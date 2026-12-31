# Lean proofs about the path search (`internal/game/nav/path.go`)

Lean 4.35.0, no Mathlib (core only), `lake build` from this directory. `Nav/Axioms.lean` prints the axioms of every
main theorem: only `propext`, `Classical.choice`, `Quot.sound` (the bit-level and packing theorems need only
`propext` and `Quot.sound`). No `sorry`, no `admit`, no custom axiom.

## What these proofs are, and are not

They are about a **mathematical model** of `searchAround`, not about the Go code. Nothing checks that the Go matches the model
beyond the reading done to write it. Also outside the model:

* **Floating point.** Weights are exact rationals. In float64, `sqrt 2`, sums and `f - g` round, so `h` may be
  inconsistent by an ULP and a no-reopen A* may return a way longer than optimal by a rounding error. Not claimed.
* **`d` is a rational in `[1,2]`**, not the real `sqrt 2`. Every theorem holds for every rational `d` with `1 <= d <= 2`
  (and `sqrt 2` is in that interval), but there are no reals here, so the step "hence for `sqrt 2`" is argued, not mechanised.
* **`PathLimit` (the 400000-node cap) is ignored.** The search is a transition system; theorems speak of every reachable state
  and of the node at which the search halts. Termination is not proved, nor that a goal is reached.
* **The `partial`/`nearest` result** (no way reaches the goal; the way ends at the expanded node of least `h`) is not modelled at all.
* The way-pulling (`straight`), `shut` boxes, `Nearest*`, the heap data structure and `Walkable` are not modelled. `shut`
  and the corner rule only remove edges, which the model allows (the graph is arbitrary). Voxel `Walkable`/`step`/`bridged` only matter
  through the fact that each edge they produce is a `Move` (below).
* Heap tie-breaking is arbitrary in the model (any open node of least `f`), which covers `Less` comparing `f` only.

## Files

* `Nav/Heuristic.lean` T1. `Nav/AStar.lean` T2 and T3 (parts 1, 2). `Nav/Lower.lean` T3 part 3. `Nav/Voxel.lean` glue.
* `Nav/Opt.lean` T4. `Nav/Axioms.lean` axiom printouts.

## T1: the heuristic is consistent (Heuristic.lean)

Model. A voxel is `(x,y,z)` over `Int`. `h(v) = max(|dx|,|dz|) + (d-1)*min(|dx|,|dz|)` for the column offset to the goal (`y` ignored),
as in `searchAround`. An edge (`Move d v w c`) is: a direction `(dx,dz)` in `{-1,0,1}^2`, not both 0; a span `s >= 1` (1 for `step`,
`i >= 2` for `bridged`); `w.x = v.x + dx*s`, `w.z = v.z + dz*s`, `y` arbitrary; cost `s` (straight) or `s*d` (diagonal), doubled
or not (`edge`). Assumed: `1 <= d <= 2`.

* `h_consistent`: for every such edge, `h v <= c + h w`. This covers level steps, bridges of any span, diagonal or straight, doubled or not.
* `h_goal_column`: `h = 0` on every voxel of the goal column (any `y`, in particular `|dy| <= 1`). `h_nonneg`: `h >= 0`.
* `admissible` (AStar.lean): for a consistent `h` that is 0 on goal nodes, `h v <= cost` of every walk from `v` to a goal node.
* `ok_voxel` (Voxel.lean): a graph all of whose edges are `Move`s, with this `h` and the goal test
  `x = gx && z = gz && |y - gy| <= 1`, meets the hypotheses of T2/T3.

Proof idea: `h` is the octagonal norm, equal to `max(|a|+(d-1)|b|, |b|+(d-1)|a|)` when `d <= 2`; each part is subadditive.
Not proved: anything about irrational `d`, or `d` outside `[1,2]` (consistency does fail for `d > 2` or `d < 1` in general).

## T2: A* without reopening is correct (AStar.lean)

Model. State: `g : V -> Option Q` (`none` is infinity), a closed set, and the stored way per node (the parent chain as a list). One
step pops an open node of least `f = g + h` that is not a goal, closes it, then relaxes its successors **in order** with exactly
`if closed || n.g + cost >= m.g { skip } else { m.g = n.g + cost; m.way = n.way ++ [m] }`. It halts on popping a goal node
(`Found`). Hypotheses `Ok`: `h u <= c + h m` for every edge, `h = 0` on goal nodes. Costs need not even be nonnegative for T2/T3.

* `inv_step`, `run_inv`: the invariants (closed nodes have `g` = true distance; every generated `g` is the cost of its stored way,
  which is a walk; every successor of a closed node has `g <= g(closed) + c`; no closed node is a goal) hold in every reachable state.
* `f_monotone`: `f` is nondecreasing along expansions: if `n` is expanded and `n'` is popped next in the resulting state,
  then `g n + h n <= g n' + h n'`.
* `pick_optimal`: the popped node's `g` is the true shortest distance (`Reach n g`, and `g <= c` for every walk of cost `c`).
* `found_optimal`: when the search halts at `n`, `way n` is a walk from `start` to `n` of cost `g n`, and `g n <= c` for every
  walk from `start` to **any** goal-column node. So the returned way is a cheapest way to the goal column.

Not proved: that the search halts; that the Go heap/`heap.Fix` implements "pop a least-`f` open node"; the parent-pointer chain is
modelled as a persistent list (`way`), which is the same data but is not the Go pointer structure.

## T3: efficiency (AStar.lean, Lower.lean)

`Optimal C`: some goal node is reachable at cost `C`, and none cheaper.

* `expanded_f_le_optimal` (part 1): any node popped, in any reachable state with any tie-breaking, has `g` = true distance and
  `g + h <= C*`. (So nothing with `f > C*` is ever expanded.)
* `cheap_nodes_closed` (part 2): when the search halts, every node `v` reachable by a walk of cost `c` with `c + h v < C*` is closed
  (was expanded), under any tie-breaking. Since `f` is nondecreasing along any walk (consistency), this is "every node reachable
  with `f < C*` along a path is expanded".
* `skip_is_not_correct` (part 3, Dechter-Pearl): an algorithm is a deterministic function from the transcript of answers
  (for each node asked about, its successor list) to its next action (ask about a node, or return a way); `start`, `goal`, `h`
  are fixed. If it is `Correct` on **every** instance for which `h` is consistent, and it returns an optimal way of cost `C*`
  after a transcript `t`, then every node `n` with a walk of cost `c`, `c + h n < C*`, occurs in `t`. Proof: otherwise add the edge
  `n -> tf` of cost `h n` to a goal `tf`; `h` stays consistent, the algorithm cannot distinguish the instances, so it returns the same
  way, which is no longer optimal.

Caveats: the lower bound needs a spare goal node `tf` with no incoming edge (`hfresh`, `tf <> start`), which exists in any grid
embedded in the unbounded integer lattice but is a hypothesis. "Algorithm" means the information model above (no
side information about the graph beyond `h`). It does not show that A* is an instance of that model (A* and the
`Alg` model are not formally connected), only that parts 1/2 hold for A* and part 3 for every correct algorithm, so A* expands
a set that every correct algorithm must contain, up to nodes with `f = C*`. Not proved: the tie-handling statement that A*
is optimal among algorithms in the strong sense of "never expands more than any other, on every instance" (that is false for
ties in general).

## T4: optimizations preserve behaviour (Opt.lean)

(a) Lazy pruning. Original per successor: skip iff `closed || skipO(g + cost, m.g)`, `cost = base` or `2*base` (`dbl`, the value
of `edge`). Lazy (as now written in `bits.go`): skip iff `closed || skipO(g + base, m.g)`; otherwise evaluate `edge`, and if it doubles
skip iff `skipO(g + 2*base, m.g)`; otherwise set `g + cost`. Needs `base >= 0` (real: `base = span` or `span*d`, `>= 1`).
`lazy_first_test_sound`: when the first test skips, the original skips, whatever `edge` returns; `lazy_skip_iff`: the two skip
predicates are equivalent; `lazy_eq_orig`: the resulting new value of `m.g` is equal. Not proved: float behaviour (`cost *= 2`
is exact in IEEE and `span*sqrt2` is computed once, so `g + 2*base` is bitwise `g + cost`, but this is a remark, not a theorem);
that the `nodes` map gets the same entries: if the `nodes[next] = m` insertion moves after the test, `len(nodes)`, which feeds `PathLimit`, changes
(the answer is unchanged only while the cap is not reached).

(b) Memoization. `memo_result`, `memoList_eq`, `empty_cache_sound`: for any function `f` (pure by assumption: the proof only
uses that `f a` is the same each time) a cache that stores only `f`'s values returns exactly `f`'s values through any sequence
of calls, starting from the empty cache. Instantiate `f := edge _ reach` over voxels, or `bridged` over `(voxel, dx, dz)`. Not proved:
that `edge`/`bridged` are pure in Go. They are only if the grid does not change during/between searches sharing the cache and the
`bridge` callback is deterministic (a bridge that reads what stands on the map only for a time breaks it; `MapBridge` warns of this).
`edge` must be cached per `reach`.

(c) Packed key. `pack x y z = x*2^32 + y*2^18 + z` over `Nat`, `x,z < 2^18`, `y < 2^14`: `unpack_pack` (inverse
`(k/2^32, k/2^18 % 2^14, k % 2^18)`), `pack_injective`, `pack_unpack` (inverse the other way for `k < 2^50`), `pack_lt` (`< 2^50`,
fits uint64). Not proved: that Go's signed `int` coordinates are in range or converted as in the model.

(d), (e) Bitset layout of `edgeSet.holds`. Over `Nat` with the exact shift/and/or expressions from `bits.go`:
`blockOf`, `wordOf`, `bitOf` and the rebuild `unX`, `unY`, `unZ`. For coordinates in `0..63`: `address_lt` (block, word, bit all `< 64`);
`rebuild_blockwordbit` (rebuild after address returns the voxel); `blockwordbit_rebuild` (address after rebuild returns
(block, word, bit), and the rebuilt voxel is in `0..63`^3). Together: `(x,y,z) <-> (block,word,bit)` is a bijection of `64^3`
onto `64^3`. `bit_read_eq_predicate`: if bit `(b,w,i)` is filled with the predicate of the rebuilt voxel (as `holds` does with `g.edge`), reading
the address of `(x,y,z)` gives the predicate of `(x,y,z)`. Not proved: the Go integer widths and `uint64` shifts, the `atomic.Pointer`
caching, `c.index*64+bit` indexing, and `&63` on negative coordinates (it is the model's `0..63` only after that mask).
The earlier `index = x + 64y + 4096z` layout is not proved (superseded).

## Findings about the Go code

No inconsistency of `h` with an edge, and no failure of the column goal test, was found: bridges, diagonals and doubling are all
covered by `h_consistent`, and `found_optimal` shows the goal-column test returns a cheapest way to the column (not to the
exact goal voxel: any voxel of the column within `|dy| <= 1` is accepted). Notes: floats (above); the `PathLimit` interaction with lazy pruning (above);
in the bridge branch `found` is shadowed by the `:=` (harmless: it is scoped to that block).
