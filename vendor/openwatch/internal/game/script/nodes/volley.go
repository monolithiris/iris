// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"

	"openwatch/internal/game/eventlog"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerVolley(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &WeaponVolley{Base: runtime.Base{State: s}, PerShot: 1, rate: 1.0}
	},
		"STUStatescriptStateWeaponVolley")
}

// WeaponVolley is a burst of shots: shot k at start + R((k / rate) * 1000); n = min(ammo / per shot, max shots); a
// finish timer (param 2) at the last shot's time and a minimum-shots timer (param 1). While active m_out_Ammo reads
// max(0, ammo0 - perShot * (shots + 1)); its readers are told of the shots at the start of the command frame after
// each (a transient timer, param 3), and at the end; at the end the variable keeps the value one ms later (the +1 ms
// rule).
type WeaponVolley struct {
	runtime.Base
	Offset  int
	Volleys int // the volley counter (the record's low byte): 1 after the first begin, one more at each
	PerShot int
	// Ammo0 is the ammunition the volley started with; ammoFloat whether its variable held it as a float (ammoValue: the begin
	// keeps that type, the outputs are integers).
	Ammo0     int
	ammoFloat bool
	rate      float64
	ramp      volleyRamp // the fire-rate ramp (m_fireRateMod); off for a volley without one
	spread0   float64
	// spreadShots and spreadDrop are the random spread muzzle's shots to full spread (m_numShotsUntilMaxSpread, the model's +0x28) and its
	// drop between shots (m_spreadProgressRecoveryBetweenShots, +0x2C); hasSpread false for another muzzle or none (the output keeps spread0).
	spreadShots, spreadDrop float32
	hasSpread               bool
	maxShots                int
	minShots                int
	links                   []*runtime.Var
	reported                int // shots of this activation already put on the component's shot list
	// whileDead is m_allowShotsWhileDead: the volley still fires when its owner is dead (the builder copies it to the volley
	// record's +0x123; the firing tick skips the owner's check / when it is
	// set). Junkrat's Total Mayhem (0x22A) and the Junkenstein/Archives enemies' death volleys set it.
	whileDead bool
	ammo      *runtime.Var
	told      expr.Value            // the ammunition its readers were last told of
	items     []runtime.PayloadItem // PayloadItems' last answer
}

// ammoLook is the timer parameter of a look at the ammunition at a frame's start.
const ammoLook = 3

func (w *WeaponVolley) OnEnter() {
	w.Offset = 0
	// the key the client gives its volley record goes up by one at every begin: begin builds it as
	// (word rec+0x18, word state+0x70, (previous record +0x1C0) + 1), so a state's volleys are 1, 2, 3
	// (pe6; was a constant 1). [state+0x1E8] is not this counter: begin and the end path both raise it on entry and
	// lower it on exit.
	w.Volleys++
	eventlog.VolleyBegan(w.Volleys)
	w.reported = 0
	w.params()
	w.madeEntity()
	w.arm()
	// Stock's begin body ends in the volley's own tick after PostShotTimers
	// set the next shot to number 0 at elapsed 0; the tick fires while ShotTime(next) <= elapsed (: cmp
	// [+0x278], elapsed; jg) and shots remain, so the first shot leaves inside the begin, whatever ends the volley in that ms (a
	// hold that begins with one round left is aborted at once by the ammunition its output then reads).
	w.Report(w.Now())
	w.Ticks()
	w.nextLook()
}

// madeEntityBase is where the ids the volley names its projectile entity by begin: a volley that names a projectile entity
// writes the entity of its shot to m_out_ProjectileID (the made-entity variable) when it begins, and the graph's watchers of that
// variable (STUStatescriptStateWatch; a punching hero's ammunition display and barrel stacks) see one change a shot, as the retail
// server's do. The id is the server's own count (the client's is a lease or a local id nothing of the graph reads); it names
// no entity the world knows, so a graph that asks whether the entity exists still gets false, as it did with the variable
// never written (onlyAMadeEntityEnds). After commit 41dc6039. HYPOTHESIS for the id itself: any id
// no entity holds gives the watchers the same change; refuted by a retail recording whose graphs read the shot's id.
const madeEntityBase = 0x00E00000

// madeEntity writes the shot's entity to m_out_ProjectileID; a volley with no projectile entity writes nothing.
func (w *WeaponVolley) madeEntity() {
	if w.Field("m_projectileEntity") == nil {
		return
	}
	target, ok := expr.Lvalue(w.Field("m_out_ProjectileID"))
	if !ok {
		return
	}
	id := madeEntityBase + (w.Counter&0xFFF)<<8 + w.Index&0xFF
	// the client's write is queued at the clock the frame's update leaves: it lands at the frame's
	// last stop, 16F+15, so the watchers (Doomfist's 0xD0A n66 -> Wait n68) begin at the end of the shot's frame
	w.Inst.WriteNextFrame(target, true, expr.Entity{ID: uint32(id)})
}

// nextLook sets the look at the ammunition at the first frame start at or after the ms shotsAt first counts the next
// shot, while shots remain: always a frame start after now.
func (w *WeaponVolley) nextLook() {
	if w.ammo == nil {
		return
	}
	next := w.shotsAt(w.Now()-w.Start-w.Offset) + 1
	if next >= w.shotsPlanned() {
		return
	}
	counted := w.Start + w.Offset + w.countedAt(next)
	frame := w.Inst.Comp.FrameMS
	at := max((counted+frame-1)/frame*frame, (w.Now()/frame+1)*frame)
	w.TimerAt(at-w.Now(), ammoLook, true)
}

// countedAt is the first elapsed ms at which shotsAt counts shot k, searched from k / rate seconds.
func (w *WeaponVolley) countedAt(k int) int {
	e := max(0, w.ramp.shotTime(k, w.rate))
	for n := 0; n < 1000 && e > 0 && w.shotsAt(e-1) >= k; n++ {
		e--
	}
	for n := 0; n < 1000 && w.shotsAt(e) < k; n++ {
		e++
	}
	return e
}

// tell tells the ammunition's readers of its value now, when it moved since they were last told.
func (w *WeaponVolley) tell() {
	if w.ammo == nil {
		return
	}
	before := w.told
	w.told = w.ammo.Value()
	w.Inst.Changed(w.ammo, before)
}

// FiresWhileDead reports m_allowShotsWhileDead: its shots leave though its owner is dead (Junkrat's Total Mayhem, 0x022A n10/n11/n13).
func (w *WeaponVolley) FiresWhileDead() bool { return w.whileDead }

// Report puts the shots fired up to until (ms) that are not on the component's list yet on it: shot k leaves at start +
// offset + shotTime(k), at most the planned shots (combat hits with them).
func (w *WeaponVolley) Report(until int) {
	if w.Inst.Comp.OwnerDead && !w.whileDead {
		// a dead owner's volley shoots no more unless it fires while dead (whileDead). PROVEN (hy1): tests +0x123,
		// then looks the owner's id (+0xb0) up in a hash set and a hit skips the shot
		// . The set is component 0x42's store; its only writer is the
		// filter-word sync: for an entity with component 0x33 it inserts the id when the word's bit 4 is
		// set and removes it otherwise; bit 4 =: component 57 (STUBreakableComponent, mask getter
		// = bit 0x39), else HealthComponent, or component
		// 28 +0x20 & 0x2000. PROVEN (hy3) for the health path: answers false when health vt+0x78 is 0 and
		// else |vt+0x70| <= FLT_EPSILON, i.e. the
		// entity's health is zero = dead. The component-57 path is not read.
		return
	}
	for w.reported < w.shotsPlanned() {
		time := w.Start + w.Offset + w.ramp.shotTime(w.reported, w.rate)
		if time > until {
			break
		}
		impact, blast := w.packageTags(stuname.M_projectileImpact), w.packageTags(stuname.M_projectileExplosion)
		w.Inst.Comp.Shots = append(w.Inst.Comp.Shots, runtime.Shot{State: w.State, Number: w.reported, Time: time, Tagged: true, ImpactTags: impact, BlastTags: blast})
		w.reported++
	}
}

// packageTags are the tags of the ModifyHealth package of the volley's field name (its impact or its explosion:
// m_modifyHealth's m_modifyHealthTags, each STUStatescriptModifyHealthTag's m_modifyHealthTag) evaluated now; nil for none.
func (w *WeaponVolley) packageTags(name string) []uint64 {
	part, _ := w.Field(name).(data.Object)
	modify, _ := part["m_modifyHealth"].(data.Object)
	var tags []uint64
	for _, item := range data.Lst(modify[stuname.M_modifyHealthTags]) {
		if asset, ok := w.Evaluate(data.Obj(item)[stuname.M_modifyHealthTag], false).(expr.Asset); ok && asset.GUID != 0 {
			tags = append(tags, asset.GUID)
		}
	}
	return tags
}

func (w *WeaponVolley) config(name string, def expr.Value) expr.Value {
	cfg := w.Field(name)
	if cfg == nil {
		return def
	}
	return w.Evaluate(cfg, false)
}

func (w *WeaponVolley) out(name string) *runtime.Var {
	target, ok := expr.Lvalue(w.Field(name))
	if !ok {
		return nil
	}
	return w.Inst.FindVar(target.Scope, target.ID, true)
}

func (w *WeaponVolley) params() {
	w.maxShots = expr.Int(w.config("m_maxNumShots", 1))
	w.minShots = expr.Int(w.config("m_minNumShots", 1))
	w.PerShot = max(0, expr.Int(w.config("m_ammoPerShot", 1)))
	w.whileDead = expr.Truthy(w.config("m_allowShotsWhileDead", false))
	rate := w.config("m_numShotsPerSecond", 1.0)
	if rate != nil {
		w.rate = math.Max(1e-5, expr.Float(rate))
	} else {
		w.rate = 1.0
	}
	w.ramp = w.rampOf(float32(w.rate))
	w.ammoFloat = false
	if ammo := w.out("m_out_Ammo"); ammo != nil {
		w.Ammo0 = max(0, expr.Int(ammo.Value()))
		_, w.ammoFloat = ammo.Value().(float64)
	} else {
		w.Ammo0 = w.maxShots * w.PerShot
	}
	w.spread0 = 0.0
	if spread := w.out("m_out_SpreadProgress"); spread != nil {
		// read as a graph reads it: a chase on it answers at now
		w.spread0 = min(1.0, atLeastZero(expr.Float(spread.Read())))
	}
	w.spreadModel()
	w.links = nil
	w.ammo, w.told = nil, nil
	for slot, item := range []struct {
		name  string
		value expr.Value
	}{{"m_out_Ammo", w.ammoValue(w.Ammo0)}, {"m_out_FireRate", w.rateAt(0)}, {"m_out_SpreadProgress", w.spread0}} {
		target, ok := expr.Lvalue(w.Field(item.name))
		if !ok {
			continue
		}
		v := w.Inst.FindVar(target.Scope, target.ID, true)
		before := v.Value()
		v.SetBase(item.value)
		// the publish's base write tells the variable's bindings before the volley links, as any write
		// does (a chase on it queues its let-go: chaseVar.VarWritten)
		for _, link := range slices.Clone(v.Links) {
			if link.State.Active {
				link.State.H.VarWritten(v)
			}
		}
		w.links = append(w.links, w.Link(target, slot, 0.0, true, false))
		w.Inst.Changed(v, before)
		if slot == 0 {
			w.ammo, w.told = v, v.Value()
		}
	}
}

// shotsAt is the shots fired up to elapsed ms after the start, minus one (-1 before the start).
func (w *WeaponVolley) shotsAt(elapsed int) int {
	if w.ramp.on {
		return w.ramp.shotsAt(elapsed)
	}
	if elapsed < 0 {
		return -1
	}
	return int(math.Floor(expr.F32(expr.F32(expr.F32(float64(elapsed))*ms()) * w.rate)))
}

func (w *WeaponVolley) shotsPlanned() int {
	if w.PerShot <= 0 {
		return w.maxShots
	}
	return min(w.Ammo0/w.PerShot, w.maxShots)
}

func (w *WeaponVolley) arm() {
	delay := w.Offset - (w.Now() - w.Start)
	if w.PerShot == 0 || w.minShots < w.Ammo0/w.PerShot {
		w.TimerAt(delay+w.ramp.shotTime(max(w.minShots, 1)-1, w.rate), 1, false)
	}
	w.TimerAt(delay+w.ramp.shotTime(max(w.shotsPlanned(), 1)-1, w.rate), 2, false)
}

// Tick is the volley's tick, run once at every time the component's clock stops at while the volley is on,
// after that time's events: it fires every shot whose
// ShotTime is not past the elapsed time. Two loops do it. The first, fires the shots strictly before now (cmp
// [+0x278], elapsed; jl) and runs only while the tunable byte is set, which its registration sets (: the
// word 0x101); after it may move the schedule so that the next shot is due now (an entity whose component 0x49 asks
// for it; not read further). The second, the tick's own, fires while ShotTime(next) <= elapsed (jg ends it) and
// rounds remain (+0x270 < +0x284 / +0x288). Both run under the same condition on the volley's record (+0x11C == 3, or +0x120
// with the instance's bit 19), so wherever the tick fires at all a shot leaves at the first stop at or after its
// ShotTime: the clock stops at 16F, at every due event's time and at 16F+15, so at the latest on the last ms of its frame.
func (w *WeaponVolley) Tick() {
	w.Base.Tick()
	w.Report(w.Now())
}

func (w *WeaponVolley) Timer(param int) {
	switch param {
	case 1:
		w.Inst.Follow(w.Node, "m_onMinShotsPlug", w.State)
	case 2:
		// the timer handler runs the tick, then finishes the state
		w.Report(w.Now())
		w.RequestFinish(0)
	case ammoLook:
		w.tell()
		w.nextLook()
	}
}

func (w *WeaponVolley) ammoAt(elapsed int) int {
	if elapsed < 0 {
		return w.Ammo0
	}
	return max(0, w.Ammo0-w.PerShot*(w.shotsAt(elapsed)+1))
}

// ammoValue is the ammunition the volley's begin leaves in its variable: the count it read, a float when the variable held a
// float (Doomfist's AmmoInClip #53 is one once a shell regrew, 0xD0A n35 #53 + 1.0), else an integer. Its outputs are integers
// whatever the variable held: CODE, the output getter gives slot 0 the type 2 (integer,
// (out, 2)) and max(0, +0x284 - +0x288 * (shots + 1)), and the end's bake writes it with the integer setter
// . So after a shot from a regrown clip #53 is an integer on the client
// and the Previous of n62 (0xD0A) the float the regrowth left (DLL rows of run 20261103-165146: #53 0.2 int, #7457 L1 1.0 float).
func (w *WeaponVolley) ammoValue(n int) expr.Value {
	if w.ammoFloat {
		return float64(n)
	}
	return n
}

func (w *WeaponVolley) Output(slot int) expr.Value {
	switch slot {
	case 0:
		return w.ammoAt(w.Now() - w.Start - w.Offset)
	case 1:
		return w.rateAt(w.Now() - w.Start - w.Offset)
	}
	return w.spreadAt(w.Now() - w.Start - w.Offset)
}

// spreadModel reads the volley's muzzle when it is a random spread model (the builder makes it,
// : +0x28 from m_numShotsUntilMaxSpread, +0x2C from m_spreadProgressRecoveryBetweenShots; the role table's spread_random).
func (w *WeaponVolley) spreadModel() {
	w.hasSpread = false
	n := w.Inst.Comp.Names().Spread()
	muzzle, _ := w.Field("m_projectileLaunch").(data.Object)
	if muzzle == nil || n.Random == "" || data.Str(muzzle["$"]) != n.Random {
		return
	}
	value := func(name string) float32 {
		if cfg := muzzle[name]; cfg != nil {
			return float32(expr.Float(w.Evaluate(cfg, false)))
		}
		return 0
	}
	w.spreadShots, w.spreadDrop, w.hasSpread = value(n.RandomShots), value(n.RandomRecovery), true
}

// spreadAt is the spread progress output (slot 2, m_out_SpreadProgress) elapsed ms after the first shot (the output and
// the end's bake): k = the shots fired minus one; the model's slot 5 min(1, max(0, k + 1) / shots +
// the progress at the start, +0x28C), 1 when shots is below 1e-7; for a random model with a drop (+0x2C) above 0 that less
// drop * (elapsed - t(k)) / (t(k + 1) - t(k)) while t(k) < t(k + 1), at least 0; all in float32. Another muzzle keeps the
// progress at the start.
func (w *WeaponVolley) spreadAt(elapsed int) float64 {
	if !w.hasSpread {
		return w.spread0
	}
	k := w.shotsAt(elapsed)
	progress := float32(1)
	if w.spreadShots >= 1e-7 {
		progress = min(1, float32(max(0, k+1))/w.spreadShots+float32(w.spread0))
	}
	if w.spreadDrop > 0 {
		t0, t1 := w.ramp.shotTime(k, w.rate), w.ramp.shotTime(k+1, w.rate)
		if t0 < t1 {
			progress = max(0, progress-float32(elapsed-t0)/float32(t1-t0)*w.spreadDrop)
		}
	}
	return float64(progress)
}

func (w *WeaponVolley) OnEnd(finished bool) {
	// A finish is the timer of the last shot's ShotTime, whose handler ticks first (Timer): every shot has left. An abort fires
	// nothing: the end only writes the outputs, and the events of a time run before its tick, so a shot
	// whose ShotTime is the abort's own ms, or lies between the last stop and it, is never fired (Tracer's release at elapsed
	// 650 = ShotTime(13) at 20 a second leaves 13 shots). The ammunition the end writes is the count by time one ms on
	// (: (elapsed + 1)), which holds such a shot: its round is gone although no shot left.
	if finished {
		w.Report(w.Now())
	}
	elapsed := w.Now() - w.Start - w.Offset
	values := map[int]expr.Value{0: w.ammoAt(elapsed + 1), 1: w.rateAt(elapsed), 2: w.spreadAt(elapsed)}
	for _, v := range w.links {
		for _, link := range v.Links {
			if link.State != w.State {
				continue
			}
			before := v.Value()
			if link.Slot == 0 && v == w.ammo {
				before = w.told
			}
			v.SetBase(values[link.Slot])
			w.Unlink(v, false)
			w.Inst.Changed(v, before)
			break
		}
	}
	w.links = nil
	w.ammo, w.told = nil, nil
}

// rateAt is the rate output (slot 1) elapsed ms after the start: the start rate, or the ramp's rate at that time (volley_ramp.go).
func (w *WeaponVolley) rateAt(elapsed int) float64 {
	if w.ramp.on {
		return w.ramp.rateAt(elapsed)
	}
	return w.rate
}

func (w *WeaponVolley) Payload() runtime.Payload {
	return runtime.Payload{"start": w.Start, "offset": w.Offset, "volleys": w.Volleys, "counter": w.Counter}
}

// PayloadItems is Payload as the list sorted by name (runtime.PayloadItemsOf), made with no map, and the one list while its values
// stay (Ability.PayloadItems).
func (w *WeaponVolley) PayloadItems() []runtime.PayloadItem {
	if i := w.items; i == nil || i[0].Value != w.Counter || i[1].Value != w.Offset || i[2].Value != w.Start || i[3].Value != w.Volleys {
		w.items = []runtime.PayloadItem{{Name: "counter", Value: w.Counter}, {Name: "offset", Value: w.Offset}, {Name: "start", Value: w.Start}, {Name: "volleys", Value: w.Volleys}}
	}
	return w.items
}

// SpreadAtStart is the progress of the volley's spread when it began: its m_out_SpreadProgress variable's value then, held between 0 and 1
// , which a random spread model starts from (combat's spread.go). After
// commit c6a7e5c6 (nodes/volley.go).
func (w *WeaponVolley) SpreadAtStart() float64 { return w.spread0 }
