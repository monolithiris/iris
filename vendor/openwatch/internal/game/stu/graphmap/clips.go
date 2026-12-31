// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"math"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
	"openwatch/internal/game/stu"
)

// clipsComponent is the class of the component that holds a definition's blend-tree set for its animation and the baked poses of its
// gameplay skeleton: the hull bones a map object's collision hangs on.
const clipsComponent = "STUMirroredPropAnimComponent"

// uintOf is an integer field's value with every bit it has: read as a float, a 64-bit alias or GUID would lose its low bits.
func uintOf(x any) uint64 {
	switch t := x.(type) {
	case uint64:
		return t
	case int64:
		return uint64(t)
	case uint32:
		return uint64(t)
	case int32:
		return uint64(t)
	case uint16:
		return uint64(t)
	case int16:
		return uint64(t)
	case uint8:
		return uint64(t)
	case int8:
		return uint64(t)
	case int:
		return uint64(t)
	case stu.AssetRef:
		return t.GUID
	}
	return 0
}

// component is the definition's component of a class, the first one its m_componentMap holds; nil for none.
func (v *view) component(class string) *stu.Instance {
	if len(v.doc.Instances) == 0 {
		return nil
	}
	entries, _ := v.field(v.doc.Instances[0], "m_componentMap").(stu.HashMap)
	for _, e := range entries {
		if e.Value != nil && e.Value.Class != nil && e.Value.Class.Name == class {
			return e.Value
		}
	}
	return nil
}

// clipsOf are the clips a definition plays for the aliases its graphs name, with the poses of the bones its collision hangs on:
// alias (GUID text) -> {"clip": the clip file, "seconds": its length, "samples": bone id (decimal text) -> a list of [x y z],
// "rotations": bone id -> a list of [x y z w]}. Both are needed: most door panels slide, but a hinged one only turns, as the gates of
// the Control maps do (0x1D0D and 0x1D0E, whose bone turns about one axis where it stands).
//
// It is all plain data of the component STUMirroredPropAnimComponent. The first node of its blend tree lists the aliases
// (m_childConditions) and, at the same places, the node each plays (m_childNodeIndices, a table of bytes); that node's
// m_animDataIndex picks the entry of m_animDatas with the file (m_animationGUID) and the seconds (m_animDuration). m_poseDatas has the
// baked poses: for each clip m_numFrames samples of the bones in m_skeleton.m_boneIds, a rotation and then a translation for each
// bone, sample k of n being the clip at k * seconds / (n - 1).
//
// Nil for a definition without the component. A clip that does not read is left out, and the issues name it.
//
// The samples of a bone the clip file keys are the file's own, one a frame (clipFrames); the baked poses are those of the other
// bones, and of all where the file does not read. The baked poses are coarse: Lijiang's spawn door 0x1D0E bakes its opening 0x3835 in 3 samples
// (0, 50.6 and 101.2 degrees on its leaf, bone 137), while the file keys the leaf on 10 of its 11 frames along 101.2 x (3u^2 - 2u^3),
// the curve the stock client's hull body follows over the door's 2 s (MEASURED, s35 hull probe, run 20261107-135851): the client
// plays the clip's keys, stretched linearly over the Anim state's m_playOverDuration (rate 1/duration, the layer tick
// advancing the entry's time linearly), so the easing is the clip's own and no curve of the Anim state.
func (m *Mapper) clipsOf(src Source, doc *stu.Doc, definition uint64) (Object, []string) {
	v := m.newView(doc)
	component := v.component(clipsComponent)
	if component == nil {
		return nil, nil
	}
	set := v.instance(component, "m_blendTreeSingle")
	tree := v.instance(v.instance(set, "m_blendTreeItem"), "m_gameData")
	nodes, clips := v.list(tree, "m_nodes"), v.list(tree, "m_animDatas")
	bake := v.instance(set, "m_gamedataGlobal")
	skeleton, poses := v.instance(bake, "m_skeleton"), v.list(bake, "m_poseDatas")
	if len(nodes) == 0 {
		return nil, nil
	}
	aliases := v.list(asInstance(nodes[0]), "m_childConditions")
	played := v.list(asInstance(nodes[0]), "m_childNodeIndices")
	var bones []uint32
	for _, b := range v.list(skeleton, "m_boneIds") {
		bones = append(bones, uint32(uintOf(b)))
	}
	var issues []string
	report := func(format string, args ...any) {
		issues = append(issues, fmt.Sprintf("definition %016X: clips: ", definition)+fmt.Sprintf(format, args...))
	}
	out := Object{}
	for i, entry := range aliases {
		alias := uintOf(v.field(asInstance(entry), "m_animAliasGUID"))
		if alias == 0 || i >= len(played) {
			continue
		}
		at := int(uintOf(played[i]))
		if at < 1 || at >= len(nodes) {
			report("alias %016X plays node %d of %d", alias, at, len(nodes))
			continue
		}
		index := int(v.number(asInstance(nodes[at]), "m_animDataIndex", 0))
		if index < 0 || index >= len(clips) {
			continue // the alias plays nothing
		}
		clip := asInstance(clips[index])
		file := uintOf(v.field(clip, "m_animationGUID"))
		seconds := float32(v.number(clip, "m_animDuration", 0))
		var pose *stu.Instance
		for _, p := range poses {
			if uintOf(v.field(asInstance(p), "m_animationID")) == file&guidIndexMask {
				pose = asInstance(p)
			}
		}
		keyed, keyedTurns := clipFrames(src, file, bones)
		samples, turns := Object{}, Object{}
		if pose == nil || len(bones) == 0 {
			if len(bones) == 0 || len(keyed) < len(bones) {
				report("alias %016X: clip %016X has no baked poses", alias, file)
				continue
			}
		} else {
			n, vecs := int(v.number(pose, "m_numFrames", 0)), v.list(pose, "m_poseDataVecs")
			if n < 2 || len(vecs) != n*2*len(bones) {
				report("alias %016X: clip %016X has %d vectors for %d samples of %d bones", alias, file, len(vecs), n, len(bones))
				continue
			}
			for j, bone := range bones {
				track, turn := make([]any, n), make([]any, n)
				for k := range n {
					at := (k*len(bones) + j) * 2
					rotation, turned := vecs[at].(stu.Struct)
					translation, moved := vecs[at+1].(stu.Struct)
					if !turned || !moved || len(rotation.Raw) < 16 || len(translation.Raw) < 12 {
						report("alias %016X: clip %016X has no pose for sample %d of bone %d", alias, file, k, bone)
						break
					}
					t, r := structObject(translation).(Object), structObject(rotation).(Object)
					track[k], turn[k] = []any{t["X"], t["Y"], t["Z"]}, []any{r["X"], r["Y"], r["Z"], r["A"]}
				}
				samples[fmt.Sprint(bone)], turns[fmt.Sprint(bone)] = track, turn
			}
		}
		for bone, track := range keyed {
			samples[bone], turns[bone] = track, keyedTurns[bone]
		}
		out[guidText(alias)] = Object{"clip": guidText(file), "seconds": float32Value(seconds), "samples": samples, "rotations": turns}
	}
	if len(out) == 0 {
		return nil, issues
	}
	return out, issues
}

// clipFrames are an animation file's poses of those of the bones it keys (a position and a rotation), one a frame from the first
// to the last, by bone (clipsOf's "samples" and "rotations"); none when the file does not read.
func clipFrames(src Source, file uint64, bones []uint32) (samples, turns Object) {
	if src == nil || file == 0 || len(bones) == 0 {
		return nil, nil
	}
	raw, err := src.Open(props.ClipGUID(file))
	if err != nil {
		return nil, nil
	}
	clip, err := props.ReadClip(raw)
	if err != nil || clip.FPS <= 0 {
		return nil, nil
	}
	last := int(math.Round(clip.Duration * clip.FPS))
	if last < 1 {
		return nil, nil
	}
	samples, turns = Object{}, Object{}
	for k := 0; k <= last; k++ {
		poses := clip.PoseAt(float64(k) / clip.FPS)
		for _, bone := range bones {
			p, ok := poses[bone]
			if !ok || !p.HasPosition || !p.HasRotation {
				continue
			}
			key := fmt.Sprint(bone)
			track, _ := samples[key].([]any)
			samples[key] = append(track, []any{float32Value(p.Position[0]), float32Value(p.Position[1]), float32Value(p.Position[2])})
			turn, _ := turns[key].([]any)
			turns[key] = append(turn, []any{float32Value(p.Rotation[0]), float32Value(p.Rotation[1]), float32Value(p.Rotation[2]), float32Value(p.Rotation[3])})
		}
	}
	return samples, turns
}

// asInstance is a list's entry as an instance, nil for any other value.
func asInstance(x any) *stu.Instance {
	inst, _ := x.(*stu.Instance)
	return inst
}

// setClipsOf are the clips a carrying map object's model set plays for each of its aliases with no StateAnim category (the set's
// ClipAt under no category), in clipsOf's shape, for a definition with no baked poses (no STUMirroredPropAnimComponent): a payload cart (King's Row
// 0x209A, set 0xE1; its graph 0xD57 plays alias 1 = 0x1142, a 3 s loop, while it waits, 8 = 0x1168 as it starts and 0x138 = 0x1131,
// a 3 s loop, while it rolls). The client poses the cart's nodes by them, and a rider stands in the animated frame of node 2
// (CLIENT, s68 run 20261108-050944: the parent matrix the mover keeps, movedump +0x14F0 memo, rises 1.908 -> 2.223 m and tilts as
// the cart starts to roll; node 2 of 0x1131 stands 0.28-0.31 m over that of 0x1142). The samples are the clip file's own, one a
// frame (as playedClipsOf).
func setClipsOf(src Source, set *animset.Set) (Object, []string) {
	var issues []string
	out := Object{}
	for _, alias := range set.Aliases {
		held, ok := set.ClipAt(alias, 0, nil)
		if !ok {
			continue
		}
		clip, err := readClipFile(src, props.ClipGUID(held))
		if err != nil {
			issues = append(issues, fmt.Sprintf("clip %016X: %v", props.ClipGUID(held), err))
			continue
		}
		out[guidText(alias)] = clipObject(props.ClipGUID(held), clip)
	}
	if len(out) == 0 {
		return nil, issues
	}
	return out, issues
}

// readClipFile is a clip file read from the install.
func readClipFile(src Source, file uint64) (*props.Clip, error) {
	raw, err := src.Open(file)
	if err != nil {
		return nil, err
	}
	return props.ReadClip(raw)
}

// clipObject is a clip in clipsOf's shape with the file's own samples, one a frame.
func clipObject(file uint64, clip *props.Clip) Object {
	last := int(math.Round(clip.Duration * clip.FPS))
	samples, turns := Object{}, Object{}
	for k := 0; k <= last; k++ {
		for bone, p := range clip.PoseAt(float64(k) / clip.FPS) {
			if !p.HasPosition {
				continue
			}
			key := fmt.Sprint(bone)
			track, _ := samples[key].([]any)
			samples[key] = append(track, []any{float32Value(p.Position[0]), float32Value(p.Position[1]), float32Value(p.Position[2])})
			if p.HasRotation {
				turn, _ := turns[key].([]any)
				turns[key] = append(turn, []any{float32Value(p.Rotation[0]), float32Value(p.Rotation[1]), float32Value(p.Rotation[2]), float32Value(p.Rotation[3])})
			}
		}
	}
	return Object{"clip": guidText(file), "seconds": float32Value(float32(clip.Duration)), "samples": samples, "rotations": turns}
}

// playedClipsOf are the clips the blend-tree set of a made entity's model plays only while a StateAnim holds the alias (the
// set's branch "the parameter holds some alias", animset ConditionAlias), in clipsOf's shape: a definition that has no baked
// poses (no STUMirroredPropAnimComponent) but whose bones the clip moves all the same, as Ice Wall's pillar 0x932 (set 0x34A: alias 2 plays the
// one frame 0x333D with no StateAnim on, the rise 0x32A3 under n17). The samples are the clip file's own, one a frame.
func playedClipsOf(src Source, set *animset.Set) (Object, []string) {
	var issues []string
	out := Object{}
	for _, alias := range set.Aliases {
		held, ok := set.ClipAt(alias, alias, nil)
		if base, plain := set.ClipAt(alias, 0, nil); !ok || !plain || held == base {
			continue
		}
		file := props.ClipGUID(held)
		raw, err := src.Open(file)
		var clip *props.Clip
		if err == nil {
			clip, err = props.ReadClip(raw)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("clip %016X: %v", file, err))
			continue
		}
		last := int(math.Round(clip.Duration * clip.FPS))
		samples, turns := Object{}, Object{}
		for k := 0; k <= last; k++ {
			for bone, p := range clip.PoseAt(float64(k) / clip.FPS) {
				if !p.HasPosition {
					continue
				}
				key := fmt.Sprint(bone)
				track, _ := samples[key].([]any)
				samples[key] = append(track, []any{float32Value(p.Position[0]), float32Value(p.Position[1]), float32Value(p.Position[2])})
				if p.HasRotation {
					turn, _ := turns[key].([]any)
					turns[key] = append(turn, []any{float32Value(p.Rotation[0]), float32Value(p.Rotation[1]), float32Value(p.Rotation[2]), float32Value(p.Rotation[3])})
				}
			}
		}
		out[guidText(alias)] = Object{"clip": guidText(file), "seconds": float32Value(float32(clip.Duration)), "samples": samples, "rotations": turns}
	}
	if len(out) == 0 {
		return nil, issues
	}
	return out, issues
}

// idleComponent is the class of the component whose idle animation a definition's bodies hang on.
const idleComponent = "STUMirroredIdleAnimComponent"

// idleClipOf is the idle animation of the bones a definition's collision hangs on, in clipsOf's form ({"clip", "seconds",
// "samples", "rotations"}) with the file's frame rate ("fps", when the file reads), for the client plays it over and over and its hull bodies follow (match.solid.idleAt). The bones are the
// component's m_gameDataSkeleton.m_boneIds. The samples are the file's own keys, one a frame over its length (clipFrames), when it
// keys every one of those bones; else the component's baked server pose (m_gameDataAnimation: m_poseData's m_numFrames samples of
// the bones over m_totalTimeS, each a rotation then a translation, the sample k at k * seconds / (n - 1)). DATA: the pit platforms of
// Volskaya (definition 0x516, bone 1) bake 20 samples over 2 s: the bone rises 4.0 cm and sinks 7.7 cm and turns up to 2.3 degrees
// about x. Nil for a definition without the component or with fewer than two samples; the issues say why one does not read.
func (m *Mapper) idleClipOf(src Source, doc *stu.Doc, definition uint64) (Object, []string) {
	v := m.newView(doc)
	root := v.component(idleComponent)
	if root == nil {
		return nil, nil
	}
	var bones []uint32
	for _, b := range v.list(v.instance(root, "m_gameDataSkeleton"), "m_boneIds") {
		bones = append(bones, uint32(uintOf(b)))
	}
	if len(bones) == 0 {
		return nil, nil
	}
	file := v.ref(root, "m_idleAnimation")
	seconds, fps := 0.0, 0.0
	raw, err := src.Open(props.ClipGUID(file))
	var clip *props.Clip
	if err == nil {
		clip, err = props.ReadClip(raw)
	}
	if err == nil {
		fps = clip.FPS
	}
	samples, turns := clipFrames(src, file, bones)
	if err == nil && len(samples) == len(bones) && len(turns) == len(bones) {
		seconds = clip.Duration
	}
	if seconds <= 0 {
		anim := v.instance(root, "m_gameDataAnimation")
		baked := v.instance(anim, "m_poseData")
		n, vecs := int(v.number(baked, "m_numFrames", 0)), v.list(baked, "m_poseDataVecs")
		if n < 2 {
			return nil, nil
		}
		if len(vecs) != n*2*len(bones) {
			return nil, []string{fmt.Sprintf("definition %016X: idle: %d vectors for %d samples of %d bones", definition, len(vecs), n, len(bones))}
		}
		seconds, samples, turns = v.number(anim, "m_totalTimeS", 0), Object{}, Object{}
		for j, bone := range bones {
			track, turn := make([]any, n), make([]any, n)
			for k := range track {
				q, qok := vecs[(k*len(bones)+j)*2].(stu.Struct)
				at, ok := vecs[(k*len(bones)+j)*2+1].(stu.Struct)
				if !ok || !qok || len(at.Raw) < 12 || len(q.Raw) < 16 {
					return nil, []string{fmt.Sprintf("definition %016X: idle: no pose for sample %d of bone %d", definition, k, bone)}
				}
				s, r := structObject(at).(Object), structObject(q).(Object)
				track[k], turn[k] = []any{s["X"], s["Y"], s["Z"]}, []any{r["X"], r["Y"], r["Z"], r["A"]}
			}
			samples[fmt.Sprint(bone)], turns[fmt.Sprint(bone)] = track, turn
		}
	}
	if seconds <= 0 {
		return nil, nil
	}
	out := Object{"clip": guidText(props.ClipGUID(file)), "seconds": float32Value(float32(seconds)), "samples": samples, "rotations": turns}
	if fps > 0 {
		out["fps"] = float32Value(float32(fps)) // a placeable's m_startFrame counts the file's frames
	}
	return out, nil
}
